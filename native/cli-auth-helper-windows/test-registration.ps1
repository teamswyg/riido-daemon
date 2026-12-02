# Verify the normal CLI/worker path on a fresh, disposable GitHub Windows runner.
# This fixture never calls an interactive CNG operation or a remote OAuth API.
#Requires -Version 7.1
$ErrorActionPreference = 'Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'Requires a disposable hosted Windows job.'
}
$registration = 'HKLM:\SOFTWARE\Riido\CLI Custody\v1'
if (Test-Path $registration) { throw 'Existing installation. Fixture refused.' }
$tmp = New-TemporaryFile
Remove-Item -LiteralPath $tmp
New-Item -Type Directory -Path $tmp | Out-Null
$source = Join-Path $tmp 'windows-custody'
New-Item -Type Directory -Path $source | Out-Null
Copy-Item -LiteralPath 'packaging/windows-cli-custody/Register-RiidoCliCustody.ps1' -Destination $source
$register = Join-Path $source 'Register-RiidoCliCustody.ps1'
$cli = Join-Path $tmp 'riido.exe'
$helper = Join-Path $tmp 'riido-cli-auth-helper.exe'
$cert = $null
$rootCert = $null
$installed = $null
try {
    go build -o $cli ./cmd/riido
    if ($LASTEXITCODE -ne 0) { throw 'CLI build failed' }
    go build -o $helper ./cmd/riido-windows-custody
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
    Write-Output 'Both Authenticode signatures verified. Registering the temporary release.'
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
