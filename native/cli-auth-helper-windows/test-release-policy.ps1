# Synthetic policy inputs only. Real Authenticode is exercised by test-registration.
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/release-policy.ps1"
$cert = [pscustomobject]@{
    Subject = 'CN=Riido isolated CI ' + [guid]::NewGuid()
    NotBefore = [datetime]::UtcNow.AddMinutes(-5)
    NotAfter = [datetime]::UtcNow.AddHours(2)
}
$cert | Add-Member NoteProperty Issuer $cert.Subject
$sig = [pscustomobject]@{ SignerCertificate = $cert; TimeStamperCertificate = $null }
function Expect-Rejection([scriptblock]$Check) {
    try { & $Check } catch { if ($_.Exception.Message -like 'Missing Authenticode timestamp*') { return }; throw }
    throw 'A missing timestamp was accepted.'
}
Expect-Rejection { Assert-ReleaseTimestamp $sig 'v1.2.3' }
$sig.TimeStamperCertificate = [object]::new()
Assert-ReleaseTimestamp $sig 'v1.2.3'
$sig.TimeStamperCertificate = $null
if ($env:GITHUB_REF -like 'refs/tags/*' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {
    Expect-Rejection { Assert-ReleaseTimestamp $sig 'v0.0.0-ci' }
}
$cert.Issuer = 'CN=Other issuer'
Expect-Rejection { Assert-ReleaseTimestamp $sig 'v0.0.0-ci' }
Write-Output 'Timestamp policy passed.'

# Test altered files outside the checkout, with a clean repository as the reference.
$revision = (git rev-parse HEAD)
$work = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString('N'))
try {
    Copy-RegistrationFiles $work $revision
    $file = Join-Path $work 'Register-RiidoCliCustody.ps1'
    Add-Content -LiteralPath $file -Value '# test modification'
    $path = 'packaging/windows-cli-custody/Register-RiidoCliCustody.ps1'
    $rejected = $false
    try { Assert-RegistrationCopy $file $path $revision } catch {
        if ($_.Exception.Message -notlike 'Wrong release file*') { throw }
        $rejected = $true
    }
    if (-not $rejected) { throw 'Modified registration script accepted.' }
} finally {
    if (Test-Path -LiteralPath $work) { Remove-Item -LiteralPath $work -Recurse -Force }
}
Write-Output 'Registration source check passed.'
