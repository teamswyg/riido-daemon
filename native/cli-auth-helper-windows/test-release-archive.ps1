#Requires -Version 7.1
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/release-archive.ps1"
$errors = $null
$tokens = $null
$null = [Management.Automation.Language.Parser]::ParseFile("$PSScriptRoot/Test-RiidoReleaseZip.ps1", [ref]$tokens, [ref]$errors)
if ($errors.Count) { throw $errors[0] }

$entries = @('riido.exe', 'riido-cli-auth-helper.exe', 'WINDOWS_RELEASE.psd1', 'VERSION', 'LICENSE', 'NOTICE.md',
             'windows-custody/Register-RiidoCliCustody.ps1', 'windows-custody/README.md')
function Test-Contents([string[]]$Names, [bool]$Valid) {
    $stream = [IO.MemoryStream]::new()
    try {
        $zip = [IO.Compression.ZipArchive]::new($stream, 'Create', $true)
        try {
            foreach ($name in $Names) {
                $part = $zip.CreateEntry($name).Open()
                try { $part.WriteByte(1) } finally { $part.Dispose() }
            }
        } finally { $zip.Dispose() }
        $stream.Position = 0
        $zip = [IO.Compression.ZipArchive]::new($stream, 'Read', $true)
        try {
            $passed = $true
            try { Confirm-ArchiveLayout $zip } catch {
                if ($_.Exception.Message -notlike 'Invalid Windows ZIP*') { throw }
                $passed = $false
            }
            if ($passed -ne $Valid) { throw 'Unexpected archive verdict' }
        } finally { $zip.Dispose() }
    } finally { $stream.Dispose() }
}
Test-Contents $entries $true
foreach ($missing in $entries) { Test-Contents ($entries -cne $missing) $false }
foreach ($extra in 'riido.exe','RIIDO.EXE','../extra','extra.dll','windows-custody/other.ps1') {
    Test-Contents ($entries + $extra) $false
}
Write-Output 'Windows archive inventory passed. 1 complete layout, 13 invalid layouts.'

. "$PSScriptRoot/WindowsEvidence.ps1"
$verifier = Get-Command "$PSScriptRoot/Test-RiidoReleaseZip.ps1"
if (-not $verifier.Parameters.ContainsKey('RegistrationParameters') -or
    $verifier.Parameters['RegistrationParameters'].ParameterType -ne [switch]) {
    throw 'The archive verifier has no opt-in registration handoff.'
}
$publisher='BC'*32
$observed=@{'riido.exe'='AA'*32; 'riido-cli-auth-helper.exe'='CD'*32; 'WINDOWS_RELEASE.psd1'='EF'*32}
foreach ($arch in 'amd64','arm64') {
    $manifest=@{Arch=$arch;Version='v0.0.0-ci';Revision='a'*40;CliSha256='aa'*32;HelperSha256='cd'*32;
                PublisherCertificateSha256='11'*32;UseRegisteredCli=$true;Path='ignore'}
    $arguments=@{Publisher=$publisher;Observed=$observed;Manifest=$manifest;Arch=$arch;Version=$manifest.Version;Revision=$manifest.Revision}
    $params = Get-RiidoRegistrationParameters @arguments
    if ($params -isnot [hashtable] -or $params.Count -ne 3 -or
        $params.PublisherCertificateSha256 -cne $publisher -or $params.CliSha256 -cne $observed['riido.exe'] -or
        $params.HelperSha256 -cne $observed['riido-cli-auth-helper.exe']) { throw 'Unexpected registration parameters' }
    $params.CliSha256='0'*64
    if ((Get-RiidoRegistrationParameters @arguments).CliSha256 -cne ('AA'*32)) { throw 'Previous result mutated input' }
    foreach ($key in 'Arch','Version','Revision','CliSha256','HelperSha256') {
        $bad=$arguments.Clone()
        $bad.Manifest=$manifest.Clone()
        $bad.Manifest[$key]='0'*64
        $rejected=$false
        try { Get-RiidoRegistrationParameters @bad | Out-Null } catch { $rejected=$true }
        if (-not $rejected) { throw "Different $key accepted" }
    }
    foreach ($key in 'riido.exe','riido-cli-auth-helper.exe') {
        $bad=$arguments.Clone()
        $bad.Observed=$observed.Clone()
        $bad.Observed.Remove($key)
        $rejected=$false
        try { Get-RiidoRegistrationParameters @bad | Out-Null } catch { $rejected=$true }
        if (-not $rejected) { throw "Missing $key accepted" }
    }
}
Write-Output 'Both architectures returned only the three approved registration parameters and rejected 14 mismatches.'

# Run the operator entry point against a local stand-in for the signed ZIP
# check. The native job separately requires rejection of an untimestamped ZIP.
$dir = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $dir | Out-Null
try {
    $plan = Join-Path $dir 'Test-RiidoUpdatePlan.ps1'
    Copy-Item -LiteralPath "$PSScriptRoot/Test-RiidoUpdatePlan.ps1" -Destination $plan
    Set-Content -LiteralPath (Join-Path $dir 'Test-RiidoReleaseZip.ps1') -Value @'
[CmdletBinding()]
param($Archive,$ArchiveSha256,$RegistrationSha256,$PublisherCertificateSha256,$Arch,$Version,$Revision,
      [switch]$RegistrationParameters)
if (!$RegistrationParameters) { throw 'Missing verification switch' }
if ($Archive -eq 'invalid') { throw 'Invalid signed ZIP' }
if ($Archive -eq 'empty') { return }
if ($Archive -eq 'extra') { Write-Output 'Extra output'; $Archive = 'previous' }
if ($Archive -eq 'repacked') { $Archive = 'current'; $ArchiveSha256 = 'a'*64 }
$tag = if ($Archive -eq 'current') { 'a' } else { 'b' }
if ($ArchiveSha256 -ne ($tag*64) -or $RegistrationSha256 -ne ($tag*64) -or
    $PublisherCertificateSha256 -ne ($tag*64) -or $Revision -ne ($tag*40) -or
    $Version -cne ('v1-'+$tag) -or $Arch -cne $expectedArch) { throw 'Mixed inputs' }
@{CliSha256=$tag*64;HelperSha256='c'*64;PublisherCertificateSha256=$PublisherCertificateSha256}
'@
    function New-Approval($file,$tag) {
        return @{Archive=$file;ArchiveSha256=$tag*64;RegistrationSha256=$tag*64;
            PublisherCertificateSha256=$tag*64;Arch=$expectedArch;Version='v1-'+$tag;Revision=$tag*40}
    }
    function Assert-PlanRejected($next,$previous,[string]$reason) {
        $outputLines = [Collections.Generic.List[object]]::new()
        try {
            & $plan -Arch $expectedArch -Candidate $next -Rollback $previous |
                ForEach-Object { $outputLines.Add($_) }
        } catch {
            if ($_.Exception.Message -cne $reason -or $outputLines.Count) { throw }
            return
        }
        throw "Plan should fail with $reason"
    }
    foreach ($expectedArch in 'amd64','arm64') {
        $next = New-Approval 'current' 'a'
        $previous = New-Approval 'previous' 'b'
        $result = & $plan -Arch $expectedArch -Candidate $next -Rollback $previous
        if ($result -isnot [string] -or $result -cne "Verified distinct update and rollback packages for $expectedArch") {
            throw 'Unexpected plan result'
        }
        Assert-PlanRejected $next $next 'Duplicate ZIP digest'
        $bad = $previous.Clone()
        $bad.Arch = if ($expectedArch -eq 'amd64') { 'arm64' } else { 'amd64' }
        Assert-PlanRejected $next $bad 'Unexpected architecture'
        Assert-PlanRejected $bad $previous 'Unexpected architecture'
        $bad = $previous.Clone()
        $bad.Remove('Revision')
        Assert-PlanRejected $next $bad 'Invalid release record'
        $bad = $previous.Clone()
        $bad.ErrorAction = 'Continue'
        Assert-PlanRejected $next $bad 'Invalid release record'
        $bad = $previous.Clone()
        $bad.Version = @('v1-b')
        Assert-PlanRejected $next $bad 'Invalid release record'
        $bad = New-Approval 'repacked' 'a'
        $bad.ArchiveSha256 = 'd'*64
        Assert-PlanRejected $next $bad 'Duplicate executable pair'
        Assert-PlanRejected (New-Approval 'invalid' 'a') $previous 'Invalid signed ZIP'
        Assert-PlanRejected $next (New-Approval 'invalid' 'b') 'Invalid signed ZIP'
        Assert-PlanRejected $next (New-Approval 'empty' 'b') 'Incomplete ZIP verification'
        Assert-PlanRejected $next (New-Approval 'extra' 'b') 'Incomplete ZIP verification'
    }
    Write-Output 'Windows update plans passed for amd64 and arm64. 2 distinct plans, 22 rejected plans.'
} finally { Remove-Item -LiteralPath $dir -Recurse -Force }
