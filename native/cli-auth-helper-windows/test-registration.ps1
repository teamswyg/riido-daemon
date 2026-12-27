# Verify the normal CLI/worker path on a fresh, disposable GitHub Windows runner.
# This fixture never calls an interactive CNG operation or a remote OAuth API.
#Requires -Version 7.1
param([ValidateSet('amd64','arm64')][string]$Arch = 'amd64')
$ErrorActionPreference = 'Stop'
$env:CGO_ENABLED = '0'
$version = 'v0.0.0-ci'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'Requires a disposable hosted Windows job.'
}
. "$PSScriptRoot/native-checks.ps1"
Assert-NativeWindows $Arch
function Test-DenialHandoff([string]$Image, [string]$Phase) {
    $env:RIIDO_TEST_REGISTERED_CLI = $Image
    $env:RIIDO_TEST_DENIAL_PHASE = $Phase
    try {
        $testName = 'TestRegisteredWindowsDenialHandoff'
        $required = @($testName, "$testName/$Phase/browser", "$testName/$Phase/desktop")
        Invoke-NativeGoTest ./internal/securecredential '^TestRegisteredWindowsDenialHandoff$' -Required $required
    } finally {
        Remove-Item Env:RIIDO_TEST_REGISTERED_CLI,Env:RIIDO_TEST_DENIAL_PHASE -ErrorAction SilentlyContinue
    }
}

function Assert-RiidoDoctor([string]$Image, [bool]$Registered) {
    $report = & $Image doctor --json | ConvertFrom-Json
    $expectedExit = if ($Registered) { 0 } else { 6 }
    $expectedBundle = if ($Registered) { 'ok' } else { 'fail' }
    if ($LASTEXITCODE -ne $expectedExit -or $report.data.healthy -isnot [bool] -or
        $report.data.healthy -ne $Registered -or $report.data.api_verified -ne $false) {
        throw "Wrong installation verdict for registered=$Registered (exit=$LASTEXITCODE)."
    }
    $expected = @{helper_bundle=$expectedBundle; install_channel='skip'; package_version='skip'; user_auth='skip'}
    foreach ($name in $expected.Keys) {
        $checks = @($report.data.checks | Where-Object name -eq $name)
        if ($checks.Count -ne 1 -or $checks[0].status -ne $expected[$name]) { throw "Unexpected doctor check $name." }
    }
    if ($report.data.checks.name -contains 'helper_signature') { throw 'Registration is not fresh signature verification.' }
}

$registration = 'HKLM:\SOFTWARE\Riido\CLI Custody\v1'
if (Test-Path $registration) { throw 'Existing installation. Fixture refused.' }
& "$PSScriptRoot/test-release-policy.ps1"
$tmp = New-TemporaryFile
Remove-Item -LiteralPath $tmp
New-Item -Type Directory -Path $tmp | Out-Null
$cli = Join-Path $tmp "riido_windows_${Arch}.exe"
$helper = Join-Path $tmp "riido-cli-auth-helper_windows_${Arch}.exe"
$cert = $null
$rootCert = $null
$installed = $null
. "$PSScriptRoot/test-upgrade-continuity.ps1"
$continuityProbe = $null
try {
    go build -trimpath -buildvcs=true -ldflags "-s -w -X main.binaryVersion=$version" -o $cli ./cmd/riido
    if ($LASTEXITCODE -ne 0) { throw 'CLI build failed' }
    go build -trimpath -buildvcs=true -o $helper ./cmd/riido-windows-custody
    if ($LASTEXITCODE -ne 0) { throw 'Helper build failed' }
    $preflight = @{ Arch=$Arch; Revision=(git rev-parse HEAD); InputDirectory=$tmp }
    if ($LASTEXITCODE -ne 0) { throw 'Cannot determine fixture revision.' }
    & "$PSScriptRoot/Test-RiidoSigningInputs.ps1" @preflight
    # Run only our freshly built local CLI, never arbitrary signing inputs.
    foreach ($flag in 'version','--version') {
        $label = & $cli $flag
        if ($LASTEXITCODE -ne 0 -or "$label".Trim() -cne "riido-daemon $version") { throw 'Wrong unsigned CLI version.' }
    }
    $wrong = $preflight.Clone()
    $wrong.Revision = '0' * 40
    $rejected = $false
    try { & "$PSScriptRoot/Test-RiidoSigningInputs.ps1" @wrong }
    catch {
        if ($_.Exception.Message -cne 'Unexpected or missing Windows build setting vcs.revision.') { throw }
        $rejected = $true
    }
    if (-not $rejected) { throw 'Wrong signing input revision accepted.' }
    Move-Item -LiteralPath $helper -Destination "$helper.original"
    try {
        Copy-Item -LiteralPath $cli -Destination $helper
        $rejected = $false
        try { & "$PSScriptRoot/Test-RiidoSigningInputs.ps1" @preflight }
        catch {
            if ($_.Exception.Message -cne 'Wrong Go image for riido-cli-auth-helper.') { throw }
            $rejected = $true
        }
        if (-not $rejected) { throw 'CLI accepted as signing input for helper.' }
    } finally {
        Move-Item -LiteralPath "$helper.original" -Destination $helper -Force
    }
    Write-Output "Both version commands passed and wrong revision and swapped helper rejected before signing on $Arch."
    Write-Output 'Built isolated product images. Creating temporary publisher.'
    $cert = New-SelfSignedCertificate -Type CodeSigningCert -Subject ('CN=Riido isolated CI ' + [guid]::NewGuid()) -CertStoreLocation Cert:\CurrentUser\My -NotAfter (Get-Date).AddHours(2)
    $certPath = Join-Path $tmp 'fixture.cer'
    Export-Certificate -Cert $cert -FilePath $certPath | Out-Null
    # Hosted admin fixture; the per-user root store can require a consent dialog.
    $rootCert = Import-Certificate -FilePath $certPath -CertStoreLocation Cert:\LocalMachine\Root
    foreach ($file in @($cli,$helper)) {
        $signed = Set-AuthenticodeSignature -LiteralPath $file -Certificate $cert -HashAlgorithm SHA256
        if ($signed.Status -ne 'Valid') { throw "Fixture signature status $($signed.Status)" }
    }
    $pin = $cert.GetCertHashString([Security.Cryptography.HashAlgorithmName]::SHA256)
    $cliHash = (Get-FileHash -LiteralPath $cli -Algorithm SHA256).Hash
    $helperHash = (Get-FileHash -LiteralPath $helper -Algorithm SHA256).Hash
    $record = Join-Path $tmp "riido-release_windows_${Arch}.psd1"
    $revision = (git rev-parse HEAD)
    "@{Version='$version'; Revision='$revision'; Arch='$Arch'; CliSha256='$cliHash'; HelperSha256='$helperHash'}" |
        Set-Content -LiteralPath $record -Encoding utf8BOM
    $outDir = Join-Path $tmp 'dist'
    $arguments = @{ Arch=$Arch; Version=$version; Publisher=$pin; InputDirectory=$tmp; OutputDirectory=$outDir }
    $rejected = $false
    try { & ./scripts/package-windows-signed.ps1 @arguments } catch { $rejected = $true }
    if (-not $rejected -or (Test-Path $outDir)) { throw 'An unsigned release manifest was accepted.' }
    $signed = Set-AuthenticodeSignature -LiteralPath $record -Certificate $cert -HashAlgorithm SHA256
    if ($signed.Status -ne 'Valid') { throw "Fixture manifest signature status $($signed.Status)" }
    & ./scripts/package-windows-signed.ps1 @arguments
    $zip = Join-Path $outDir "riido-daemon_windows_${Arch}.zip"
    $before = (Get-FileHash -LiteralPath $zip).Hash
    function Assert-PackageRejected($params, $reason) {
        $failed = $false
        try { & ./scripts/package-windows-signed.ps1 @params } catch { $failed = $true }
        if (-not $failed -or (Get-FileHash -LiteralPath $zip).Hash -ne $before) {
            throw "Failed to preserve previous ZIP after $reason."
        }
    }
    $bad = $arguments.Clone()
    $bad.Publisher = '0' * 64
    Assert-PackageRejected $bad 'publisher mismatch'
    $bad = $arguments.Clone()
    $bad.Version = 'v0.0.1-ci'
    Assert-PackageRejected $bad 'version mismatch'
    Move-Item -LiteralPath $helper -Destination "$helper.saved"
    try {
        Assert-PackageRejected $arguments 'missing helper'
        Copy-Item -LiteralPath $cli -Destination $helper
        Assert-PackageRejected $arguments 'substituted signed helper'
        [IO.File]::WriteAllBytes($helper, [byte[]](1,2,3))
        Assert-PackageRejected $arguments 'corrupt helper'
    } finally {
        Move-Item -LiteralPath "$helper.saved" -Destination $helper -Force
    }
    Write-Output 'Five invalid packages rejected. Previous archive preserved.'
    # Use a valid CI signature and correct image hashes. The release field
    # itself must be the reason the packager refuses to replace the ZIP.
    Move-Item -LiteralPath $record -Destination "$record.saved"
    try {
        foreach ($field in 'Version','Revision','Arch') {
            $values = @{ Version=$version; Revision=$revision; Arch=$Arch }
            foreach ($list in '@()',("@('" + $values[$field] + "')")) {
                $inputRecord = "@{Version='$version'; Revision='$revision'; Arch='$Arch'; CliSha256='$cliHash'; HelperSha256='$helperHash'}"
                $inputRecord -replace "$field='[^']+'","$field=$list" | Set-Content -LiteralPath $record -Encoding utf8BOM
                $signed = Set-AuthenticodeSignature -LiteralPath $record -Certificate $cert -HashAlgorithm SHA256
                if ($signed.Status -ne 'Valid') { throw 'Invalid fixture signature.' }
                try {
                    & ./scripts/package-windows-signed.ps1 @arguments
                    throw 'Accepted a collection-valued release field.'
                } catch {
                    if ($_.Exception.Message -cne "Invalid Windows release field $field.") { throw }
                }
                if ((Get-FileHash -LiteralPath $zip).Hash -ne $before) { throw 'Previous ZIP was replaced.' }
            }
        }
    } finally {
        Move-Item -LiteralPath "$record.saved" -Destination $record -Force
    }
    Write-Output 'Six signed manifests with list fields rejected. Previous archive preserved.'
    $expanded = Join-Path $tmp 'verified'
    Expand-Archive -LiteralPath (Join-Path $outDir "riido-daemon_windows_${Arch}.zip") -DestinationPath $expanded
    foreach ($file in @('riido.exe','riido-cli-auth-helper.exe','WINDOWS_RELEASE.psd1')) {
        if ((Get-AuthenticodeSignature -LiteralPath (Join-Path $expanded $file)).Status -ne 'Valid') { throw "Invalid packaged signature: $file." }
    }
    if ((Get-Content -LiteralPath (Join-Path $expanded 'VERSION') -Raw).Trim() -cne $version) { throw 'Wrong packaged version.' }
    $register = Join-Path $expanded 'windows-custody/Register-RiidoCliCustody.ps1'
    # Test certificates have no trusted timestamp. The release check must
    # return nothing, even when the caller asks for installer parameters.
    $archive = Join-Path $outDir ("riido-daemon_windows_" + $Arch + ".zip")
    $approved = @{
        Archive = $archive
        ArchiveSha256 = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash
        RegistrationSha256 = (Get-FileHash -LiteralPath $register -Algorithm SHA256).Hash
        PublisherCertificateSha256 = $pin
        Version = $version
        Revision = $revision
        Arch = $Arch
    }
    $rejected = $false
    try {
        & "$PSScriptRoot/Test-RiidoReleaseZip.ps1" @approved -RegistrationParameters |
            ForEach-Object { throw 'Unexpected verifier output for a test archive.' }
    } catch {
        if ($_.Exception.Message -cne 'Signature or publisher mismatch') { throw }
        $rejected = $true
    }
    if (-not $rejected -or (Test-Path $registration)) { throw 'Release check accepted or installed a test archive.' }

    # The update plan must stop on this candidate, before opening the rollback ZIP.
    $unread = $approved.Clone()
    $unread.Archive = Join-Path $tmp 'must-not-open.zip'
    $unread.ArchiveSha256 = '0'*64
    $rejected = $false
    try {
        & "$PSScriptRoot/Test-RiidoUpdatePlan.ps1" -Arch $Arch -Candidate $approved -Rollback $unread |
            ForEach-Object { throw 'Unexpected output from an unverified plan.' }
    } catch {
        if ($_.Exception.Message -cne 'Signature or publisher mismatch') { throw }
        $rejected = $true
    }
    if (-not $rejected -or (Test-Path $registration)) { throw 'Invalid update plan continued.' }
    Write-Host "Update plan on $Arch rejected an untimestamped candidate before rollback or registration."

    # Exercise the mapper and installer separately with the isolated CI pair.
    . "$PSScriptRoot/WindowsEvidence.ps1"
    . "$PSScriptRoot/release-archive.ps1"
    $fixtureManifest = Import-PowerShellDataFile -LiteralPath (Join-Path $expanded 'WINDOWS_RELEASE.psd1')
    $fixtureImages = @{'riido.exe'=$cliHash; 'riido-cli-auth-helper.exe'=$helperHash}
    $fixturePins = Get-RiidoRegistrationParameters $pin $fixtureImages $fixtureManifest $Arch $version $revision
    if ($fixturePins -isnot [hashtable] -or $fixturePins.Count -ne 3 -or
        $fixturePins.PublisherCertificateSha256 -cne $pin -or $fixturePins.CliSha256 -cne $cliHash -or
        $fixturePins.HelperSha256 -cne $helperHash) { throw 'Wrong registration parameters.' }
    Write-Output "Untimestamped archive rejected. Ephemeral registration parameters matched on $Arch."
    Write-Output "Registering the verified package on native $Arch."
    $installed = & $register @fixturePins
    if ((Get-FileHash -LiteralPath $installed -Algorithm SHA256).Hash -ne $cliHash) {
        throw 'Registered CLI differs from the verified image.'
    }
    $reportedVersion = & $installed --version
    if ($LASTEXITCODE -ne 0 -or "$reportedVersion".Trim() -cne "riido-daemon $version") {
        throw 'Registered CLI returned an unexpected version.'
    }
    # Non-interactive root help is printed to stderr.
    $helpText = & $installed --help 2>&1 | Out-String
    if ($LASTEXITCODE -ne 0 -or $helpText -notmatch '(?m)^\s*riido version\s*$') {
        throw 'Registered CLI help failed.'
    }
    Write-Output "Registered CLI version and help passed on $Arch."

    $alternate = Join-Path $tmp 'alternate'
    Copy-Item -LiteralPath $expanded -Destination $alternate -Recurse
    $secondCli = Join-Path $alternate 'riido.exe'
    $secondHelper = Join-Path $alternate 'riido-cli-auth-helper.exe'
    go build -trimpath -ldflags '-buildid=riido-registration-alternate -X main.binaryVersion=v0.0.1-ci' -o $secondCli ./cmd/riido
    if ($LASTEXITCODE -ne 0) { throw 'Alternative CLI build failed.' }
    go build -trimpath -ldflags '-buildid=riido-registration-alternate' -o $secondHelper ./cmd/riido-windows-custody
    if ($LASTEXITCODE -ne 0) { throw 'Alternative helper build failed.' }
    foreach ($file in @($secondCli,$secondHelper)) {
        if ((Set-AuthenticodeSignature -LiteralPath $file -Certificate $cert -HashAlgorithm SHA256).Status -ne 'Valid') { throw 'Alternative image signature failed.' }
    }
    $secondCliHash = (Get-FileHash $secondCli -Algorithm SHA256).Hash
    $secondHelperHash = (Get-FileHash $secondHelper -Algorithm SHA256).Hash
    if ($cliHash -eq $secondCliHash -or $helperHash -eq $secondHelperHash) { throw 'Updates must have different image pins.' }
    $alternateRegister = Join-Path $alternate 'windows-custody/Register-RiidoCliCustody.ps1'
    $upgrade = @{PublisherCertificateSha256=$pin; CliSha256=$secondCliHash; HelperSha256=$secondHelperHash}
    $rollback = @{PublisherCertificateSha256=$pin; CliSha256=$cliHash; HelperSha256=$helperHash}
    $probe = Join-Path $tmp 'standard-upgrade.test.exe'
    go test -c -o $probe ./internal/securecredential
    if ($LASTEXITCODE -ne 0) { throw 'Standard-user probe build failed.' }
    $original = $installed
    $installed = & "$PSScriptRoot/test-standard-account.ps1" -Installed $original -Arch $Arch -Probe $probe `
        -UpgradeScript $alternateRegister -UpgradePins $upgrade -RollbackScript $register -RollbackPins $rollback
    if ($installed -eq $original) { throw 'Rollback did not select a fresh directory.' }
    Remove-Item -LiteralPath (Split-Path -Parent $original) -Recurse -Force

    $env:RIIDO_CLI_API_URL = 'http://127.0.0.1:36472'
    Write-Output 'Running normal signed CLI status against an empty slot.'
    $status = & $installed auth status --json | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0 -or $status.data.user_credential -ne 'absent' -or $status.data.api_verification -ne 'not_checked') {
        throw 'Signed normal-entry status did not return a confirmed empty isolated slot.'
    }
    Assert-RiidoDoctor $installed $true
    Assert-RiidoDoctor (Join-Path $expanded 'riido.exe') $false
    $env:RIIDO_TEST_REGISTERED_CLI = $installed
    try {
        Invoke-NativeGoTest ./internal/securecredential '^TestRegisteredWindowsLateRead(401|503)$' -Required TestRegisteredWindowsLateRead401,TestRegisteredWindowsLateRead503
        Invoke-NativeGoTest ./internal/securecredential '^TestRegisteredWindowsAccessAcrossProcesses$' -Required TestRegisteredWindowsAccessAcrossProcesses
    } finally {
        Remove-Item Env:RIIDO_TEST_REGISTERED_CLI -ErrorAction SilentlyContinue
    }
    $registry = Get-Item -LiteralPath $registration
    $active = $registry.GetValue('Directory')
    if ($active[0] -ne 0 -or $active[1] -ne 1) { throw 'Expected a single versioned registration.' }
    $continuityProbe = Start-UpgradeContinuity $tmp
    Assert-UpgradeContinuity $continuityProbe initial
    & "$PSScriptRoot/test-repeat-install.ps1"
    & "$PSScriptRoot/test-registration-target.ps1" $expanded $tmp $Arch $cert $pin $registry $installed
    $again = & $register -PublisherCertificateSha256 $pin -CliSha256 $cliHash -HelperSha256 $helperHash
    if ($again -cne $installed -or [Convert]::ToBase64String($registry.GetValue('Directory')) -cne [Convert]::ToBase64String($active)) {
        throw 'Repeating registration changed the active CLI path or pins.'
    }
    & $installed auth status --json | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Existing CLI stopped working after repeated registration.' }
    Write-Output 'Repeated registration preserved the active CLI and helper.'
    Assert-UpgradeContinuity $continuityProbe repeat
    $binary = [Microsoft.Win32.RegistryValueKind]::Binary
    $key = [Microsoft.Win32.Registry]::LocalMachine.OpenSubKey('SOFTWARE\Riido\CLI Custody\v1', $true)
    try {
        # Recreate the prior released layout and exercise the actual helper path.
        $key.SetValue('riido.exe',[Convert]::FromHexString($cliHash),$binary)
        $key.SetValue('riido-cli-auth-helper.exe',[Convert]::FromHexString($helperHash),$binary)
        $key.SetValue('Directory',[Text.Encoding]::UTF8.GetBytes((Split-Path -Parent $installed)),$binary)
        Assert-RiidoDoctor $installed $true
        Test-DenialHandoff $installed legacy
        foreach ($file in @('riido.exe','riido-cli-auth-helper.exe')) {
            $original = $key.GetValue($file)
            try {
                $key.SetValue($file,[byte[]]::new(32),$binary)
                Assert-RiidoDoctor $installed $false
            } finally { $key.SetValue($file,$original,$binary) }
        }
        & $installed auth status --json | Out-Null
        if ($LASTEXITCODE -ne 0) { throw 'Legacy registration stopped working.' }
        Assert-UpgradeContinuity $continuityProbe legacy
        $rejected = $false
        try { & $register -PublisherCertificateSha256 $pin -CliSha256 ('0' * 64) -HelperSha256 $helperHash | Out-Null } catch { $rejected = $true }
        & $installed auth status --json | Out-Null
        if (-not $rejected -or $LASTEXITCODE -ne 0) { throw 'Failed installation disturbed a working legacy registration.' }
        Assert-UpgradeContinuity $continuityProbe rejected-update

        $shared = & "$PSScriptRoot/test-concurrent-registration.ps1" $register $pin $cliHash $helperHash $registry $installed
        Assert-UpgradeContinuity $continuityProbe parallel-repeat

        # Concurrent administrators publish independently verified directories.
        $install = {
            param($reg,$certPin,$cliPin,$helperPin)
            & $reg -PublisherCertificateSha256 $certPin -CliSha256 $cliPin -HelperSha256 $helperPin
        }
        $jobs = @(
            Start-Job -ScriptBlock $install -ArgumentList $register,$pin,$cliHash,$helperHash
            Start-Job -ScriptBlock $install -ArgumentList $alternateRegister,$pin,$secondCliHash,$secondHelperHash
        )
        try {
            $updates = @($jobs | Wait-Job | Receive-Job -ErrorAction Stop)
            if ($updates.Count -ne 2) { throw 'Both registrations must finish.' }
            # Neither the active nor retired image may consult stale legacy pins.
            $key.SetValue('riido.exe',[byte[]]::new(32),$binary)
            $key.SetValue('riido-cli-auth-helper.exe',[byte[]]::new(32),$binary)
            $current = $key.GetValue('Directory')
            $selected = Join-Path ([Text.Encoding]::UTF8.GetString($current,66,$current.Length-66)) 'riido.exe'
            if ($updates -notcontains $selected) { throw 'Unexpected selected release.' }
            foreach ($image in $updates) {
                & $image auth status --json | Out-Null
                if (($image -eq $selected) -ne ($LASTEXITCODE -eq 0)) { throw 'Concurrent registration selected inconsistent binaries.' }
                Assert-RiidoDoctor $image ($image -eq $selected)
            }
            # Exercise both directions with known image pairs regardless of which installer won.
            $newImage = & $alternateRegister -PublisherCertificateSha256 $pin -CliSha256 $secondCliHash -HelperSha256 $secondHelperHash
            if ($updates -notcontains $newImage) { $updates += $newImage }
            if ((Get-FileHash -LiteralPath $newImage -Algorithm SHA256).Hash -ne $secondCliHash) { throw 'Unexpected upgrade image.' }
            Test-DenialHandoff $newImage replacement
            $oldImage = & $register -PublisherCertificateSha256 $pin -CliSha256 $cliHash -HelperSha256 $helperHash
            if ($updates -notcontains $oldImage) { $updates += $oldImage }
            if ((Get-FileHash -LiteralPath $oldImage -Algorithm SHA256).Hash -ne $cliHash) { throw 'Unexpected rollback image.' }
            Test-DenialHandoff $oldImage restored
            # Resume the concurrent registration drill with its original winner.
            $key.SetValue('Directory',$current,$binary)
            Assert-RiidoDoctor $selected $true
            & $installed auth status --json | Out-Null
            if ($LASTEXITCODE -eq 0) { throw 'Retired release still accepted using legacy pins.' }
            # Start the rollback drill on the alternate pair regardless of which job won.
            $candidate = & $alternateRegister -PublisherCertificateSha256 $pin -CliSha256 $secondCliHash -HelperSha256 $secondHelperHash
            if ($updates -notcontains $candidate) { $updates += $candidate }
            if ((Get-FileHash -LiteralPath $candidate -Algorithm SHA256).Hash -ne $secondCliHash) {
                throw 'Alternate CLI was not installed.'
            }
            & "$PSScriptRoot/test-session-path.ps1" $register $installed $candidate
            Assert-UpgradeContinuity $continuityProbe replacement
            $beforeRollback = [Convert]::ToBase64String($key.GetValue('Directory'))
            $rejected = $false
            try {
                & $register -PublisherCertificateSha256 $pin -CliSha256 $cliHash -HelperSha256 $secondHelperHash | Out-Null
            } catch { $rejected = $true }
            & $candidate auth status --json | Out-Null
            if (-not $rejected -or $LASTEXITCODE -ne 0 -or [Convert]::ToBase64String($key.GetValue('Directory')) -cne $beforeRollback) {
                throw 'Mismatched rollback disturbed the active pair.'
            }

            Assert-UpgradeContinuity $continuityProbe rejected-rollback
            $pins = @{ PublisherCertificateSha256=$pin; CliSha256=$cliHash; HelperSha256=$helperHash }
            $interrupt = Join-Path $PSScriptRoot 'test-interrupted-registration.ps1'
            & $interrupt copy $register $pins $registry
            Assert-UpgradeContinuity $continuityProbe interrupted-copy
            $restored = & $interrupt publish $register $pins $registry
            if ($updates -contains $restored -or $installed -eq $restored) { throw 'Rollback reused a retired directory.' }
            $updates += $restored
            Assert-UpgradeContinuity $continuityProbe interrupted-publish
            $retried = & $register @pins
            if ($retried -cne $restored) { throw 'Retry replaced the already published pair.' }
            Write-Host 'Retry after interrupted publication reused the working CLI path.'
            $restoredHelper = Join-Path (Split-Path -Parent $restored) 'riido-cli-auth-helper.exe'
            if ((Get-FileHash -LiteralPath $restored -Algorithm SHA256).Hash -ne $cliHash -or
                (Get-FileHash -LiteralPath $restoredHelper -Algorithm SHA256).Hash -ne $helperHash) {
                throw 'Rollback did not restore both original images.'
            }
            & "$PSScriptRoot/test-session-path.ps1" $register $candidate $restored
            Assert-UpgradeContinuity $continuityProbe restored
            $finished = $continuityProbe
            $continuityProbe = $null
            Stop-UpgradeContinuity $finished
            $status = & $restored auth status --json | ConvertFrom-Json
            if ($LASTEXITCODE -ne 0 -or $status.data.user_credential -ne 'absent' -or $status.data.api_verification -ne 'not_checked') {
                throw 'Restored CLI did not confirm the empty slot.'
            }
            foreach ($retired in (@($installed,$shared) + $updates | Select-Object -Unique)) {
                if ($retired -eq $restored) { continue }
                & $retired auth status --json | Out-Null
                if ($LASTEXITCODE -eq 0) { throw 'A retired CLI became active after rollback.' }
            }
            Write-Output 'Rollback rejected mixed pins, restored the original pair and denied retired paths.'

            # A damaged helper pin must not select a stale or partially trusted pair.
            $priorPath = $env:Path
            $wrong = $key.GetValue('Directory')
            $wrong[34] = $wrong[34] -bxor 1
            $key.SetValue('Directory',$wrong,$binary)
            $blocked = $false
            try { & $register -UseRegisteredCli | Out-Null } catch { $blocked = $true }
            if (-not $blocked -or $priorPath -cne $env:Path) { throw 'Mismatched helper pin changed PATH.' }
            # A malformed new record may never fall back to old, valid pins.
            $key.SetValue('Directory',[byte[]](0,2),$binary)
            Assert-RiidoDoctor $selected $false
            Write-Output "Doctor verified current, legacy, copied, mismatched, retired and corrupt installations on $Arch."
            & $installed auth status --json | Out-Null
            if ($LASTEXITCODE -eq 0) { throw 'Corrupt registration used stale pins.' }
            & "$PSScriptRoot/test-fresh-shell.ps1" $register $installed -ExpectFailure
            Write-Host 'Corrupt registration prevented shell startup.'
            $priorPath = $env:Path
            $blocked = $false
            try { & $register -UseRegisteredCli | Out-Null } catch { $blocked = $true }
            if (-not $blocked -or $priorPath -cne $env:Path) { throw 'Corrupt registration changed PATH.' }
        } finally {
            $jobs | Remove-Job -Force
            foreach ($image in (@($shared) + $updates | Select-Object -Unique)) { Remove-Item -LiteralPath (Split-Path -Parent $image) -Recurse -Force }
        }
    } finally { $key.Dispose(); $registry.Dispose() }
    & $cli auth status --json | Out-Null
    if ($LASTEXITCODE -eq 0) { throw 'Unregistered copy accessed protected status.' }
    Write-Output 'Signed CLI and helper enrollment, private pipes, empty-slot status, and unregistered-copy denial passed.'
} finally {
    if ($continuityProbe) {
        try { Stop-UpgradeContinuity $continuityProbe } catch { Write-Warning 'Upgrade probe aborted.' }
    }
    if (Test-Path $registration) { Remove-Item -LiteralPath $registration -Recurse -Force }
    if ($installed) { Remove-Item -LiteralPath (Split-Path -Parent $installed) -Recurse -Force }
    if ($rootCert) { Remove-Item -LiteralPath ("Cert:\LocalMachine\Root\" + $rootCert.Thumbprint) }
    if ($cert) { Remove-Item -LiteralPath ("Cert:\CurrentUser\My\" + $cert.Thumbprint) -DeleteKey -Force -Confirm:$false }
    Remove-Item -LiteralPath $tmp -Recurse -Force
}
