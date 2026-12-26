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

# In PowerShell a collection on the left of -cne filters values instead of
# returning a single Boolean. Empty lists and lists of matches are both false.
$release = @{ Version='v1.2.3'; Revision=$revision; Arch='amd64'; CliSha256='B'*64; HelperSha256='c'*64 }
Assert-ReleaseRecord $release 'amd64' 'v1.2.3' $revision
function Expect-InvalidRecord([hashtable]$Record) {
    try { Assert-ReleaseRecord $Record 'amd64' 'v1.2.3' $revision }
    catch { if ($_.Exception.Message -like 'Invalid Windows release field *') { return }; throw }
    throw 'Accepted invalid Windows release metadata.'
}
foreach ($field in $release.Keys) {
    $bad = $release.Clone()
    $bad.Remove($field)
    Expect-InvalidRecord $bad
    $bad[$field] = @()
    Expect-InvalidRecord $bad
    $bad[$field] = @($release[$field])
    Expect-InvalidRecord $bad
    $bad[$field] = $true
    Expect-InvalidRecord $bad
}
foreach ($field in 'CliSha256','HelperSha256') {
    $bad = $release.Clone()
    foreach ($value in ('0'*63),('X'*64),('0'*64 + "`n")) {
        $bad[$field] = $value
        Expect-InvalidRecord $bad
    }
}
foreach ($field in 'Version','Revision','Arch') {
    $bad = $release.Clone()
    $bad[$field] = $release[$field].ToUpperInvariant()
    if ($bad[$field] -ceq $release[$field]) { $bad[$field] += 'X' }
    Expect-InvalidRecord $bad
}
Write-Output 'Windows manifest schema passed. One valid and 29 invalid records checked.'

# Keep the pre-sign check and the final packager on the same metadata policy.
$validSettings = @{GOOS='windows';GOARCH='amd64';'vcs'='git';'vcs.revision'=$revision;'vcs.modified'='false'}
Assert-WindowsBuildSettings $validSettings 'amd64' $revision
foreach ($field in $validSettings.Keys) {
    foreach ($replacement in $null,'unexpected') {
        $settings = $validSettings.Clone()
        if ($null -eq $replacement) { $settings.Remove($field) } else { $settings[$field] = $replacement }
        $refused = $false
        try { Assert-WindowsBuildSettings $settings 'amd64' $revision }
        catch {
            if ($_.Exception.Message -notlike 'Unexpected or missing Windows build setting *') { throw }
            $refused = $true
        }
        if (-not $refused) { throw "Incorrect build setting accepted for $field." }
    }
}
Write-Output 'Build metadata policy passed. 10 missing or mismatched settings rejected.'
