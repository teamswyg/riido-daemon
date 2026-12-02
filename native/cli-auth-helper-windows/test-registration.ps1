# Verify the normal CLI/worker path on a fresh, disposable GitHub Windows runner.
# This fixture never calls an interactive CNG operation or a remote OAuth API.
#Requires -Version 7.1
param([ValidateSet('amd64','arm64')][string]$Arch = 'amd64')
$ErrorActionPreference = 'Stop'
$env:GOARCH = $Arch
$env:CGO_ENABLED = '0'
$version = 'v0.0.0-ci'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'Requires a disposable hosted Windows job.'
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
    if ($Arch -eq 'arm64') { Write-Output 'Verified signed ARM64 release package.'; return }
    $register = Join-Path $expanded 'windows-custody/Register-RiidoCliCustody.ps1'
    Write-Output 'Registering the verified package on native x64.'
    $installed = & $register -PublisherCertificateSha256 $pin -CliSha256 $cliHash -HelperSha256 $helperHash
    $env:RIIDO_CLI_API_URL = 'http://127.0.0.1:36472'
    Write-Output 'Running normal signed CLI status against an empty slot.'
    $status = & $installed auth status --json | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0 -or $status.data.user_credential -ne 'absent' -or $status.data.api_verification -ne 'not_checked') {
        throw 'Signed normal-entry status did not return a confirmed empty isolated slot.'
    }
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
