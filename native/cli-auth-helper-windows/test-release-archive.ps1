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
