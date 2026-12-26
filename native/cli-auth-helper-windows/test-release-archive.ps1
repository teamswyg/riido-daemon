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
