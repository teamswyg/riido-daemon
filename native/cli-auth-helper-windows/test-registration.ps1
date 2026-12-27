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
$tmp = New-TemporaryFile
Remove-Item -LiteralPath $tmp
New-Item -Type Directory -Path $tmp | Out-Null
$cli = Join-Path $tmp "riido_windows_${Arch}.exe"
$helper = Join-Path $tmp "riido-cli-auth-helper_windows_${Arch}.exe"
$cert = $null
$rootCert = $null
$installed = $null
try {
    go build -trimpath -buildvcs=true -ldflags "-s -w -X main.binaryVersion=$version" -o $cli ./cmd/riido
    if ($LASTEXITCODE -ne 0) { throw 'CLI build failed' }
    go build -trimpath -buildvcs=true -o $helper ./cmd/riido-windows-custody
    if ($LASTEXITCODE -ne 0) { throw 'Helper build failed' }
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
    $expanded = Join-Path $tmp 'verified'
    Expand-Archive -LiteralPath (Join-Path $outDir "riido-daemon_windows_${Arch}.zip") -DestinationPath $expanded
    foreach ($file in @('riido.exe','riido-cli-auth-helper.exe','WINDOWS_RELEASE.psd1')) {
        if ((Get-AuthenticodeSignature -LiteralPath (Join-Path $expanded $file)).Status -ne 'Valid') { throw "Invalid packaged signature: $file." }
    }
    if ((Get-Content -LiteralPath (Join-Path $expanded 'VERSION') -Raw).Trim() -cne $version) { throw 'Wrong packaged version.' }
    $register = Join-Path $expanded 'windows-custody/Register-RiidoCliCustody.ps1'
    Write-Output "Registering the verified package on native $Arch."
    $installed = & $register -PublisherCertificateSha256 $pin -CliSha256 $cliHash -HelperSha256 $helperHash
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
        $rejected = $false
        try { & $register -PublisherCertificateSha256 $pin -CliSha256 ('0' * 64) -HelperSha256 $helperHash | Out-Null } catch { $rejected = $true }
        & $installed auth status --json | Out-Null
        if (-not $rejected -or $LASTEXITCODE -ne 0) { throw 'Failed installation disturbed a working legacy registration.' }

        # Concurrent administrators publish independently verified directories.
        $alternate = Join-Path $tmp 'alternate'
        Copy-Item -LiteralPath $expanded -Destination $alternate -Recurse
        $secondCli = Join-Path $alternate 'riido.exe'
        $secondHelper = Join-Path $alternate 'riido-cli-auth-helper.exe'
        go build -trimpath -ldflags '-buildid=riido-registration-alternate' -o $secondCli ./cmd/riido
        if ($LASTEXITCODE -ne 0) { throw 'Alternative CLI build failed.' }
        go build -trimpath -ldflags '-buildid=riido-registration-alternate' -o $secondHelper ./cmd/riido-windows-custody
        if ($LASTEXITCODE -ne 0) { throw 'Alternative helper build failed.' }
        foreach ($file in @($secondCli,$secondHelper)) {
            if ((Set-AuthenticodeSignature -LiteralPath $file -Certificate $cert -HashAlgorithm SHA256).Status -ne 'Valid') { throw 'Alternative image signature failed.' }
        }
        $secondCliHash = (Get-FileHash $secondCli -Algorithm SHA256).Hash
        $secondHelperHash = (Get-FileHash $secondHelper -Algorithm SHA256).Hash
        if ($cliHash -eq $secondCliHash -or $helperHash -eq $secondHelperHash) { throw 'Updates must have different image pins.' }
        $install = {
            param($reg,$certPin,$cliPin,$helperPin)
            & $reg -PublisherCertificateSha256 $certPin -CliSha256 $cliPin -HelperSha256 $helperPin
        }
        $alternateRegister = Join-Path $alternate 'windows-custody/Register-RiidoCliCustody.ps1'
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
            # A malformed new record may never fall back to old, valid pins.
            $key.SetValue('Directory',[byte[]](0,2),$binary)
            Assert-RiidoDoctor $selected $false
            Write-Output "Doctor verified current, legacy, copied, mismatched, retired and corrupt installations on $Arch."
            & $installed auth status --json | Out-Null
            if ($LASTEXITCODE -eq 0) { throw 'Corrupt registration used stale pins.' }
        } finally {
            $jobs | Remove-Job -Force
            foreach ($image in $updates) { Remove-Item -LiteralPath (Split-Path -Parent $image) -Recurse -Force }
        }
    } finally { $key.Dispose(); $registry.Dispose() }
    & $cli auth status --json | Out-Null
    if ($LASTEXITCODE -eq 0) { throw 'Unregistered copy accessed protected status.' }
    Write-Output 'Signed CLI and helper enrollment, private pipes, empty-slot status, and unregistered-copy denial passed.'
} finally {
    if (Test-Path $registration) { Remove-Item -LiteralPath $registration -Recurse -Force }
    if ($installed) { Remove-Item -LiteralPath (Split-Path -Parent $installed) -Recurse -Force }
    if ($rootCert) { Remove-Item -LiteralPath ("Cert:\LocalMachine\Root\" + $rootCert.Thumbprint) }
    if ($cert) { Remove-Item -LiteralPath ("Cert:\CurrentUser\My\" + $cert.Thumbprint) -DeleteKey -Force -Confirm:$false }
    Remove-Item -LiteralPath $tmp -Recurse -Force
}
