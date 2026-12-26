#Requires -Version 7.1
function Confirm-ArchiveLayout([IO.Compression.ZipArchive]$Zip) {
    $remaining = [Collections.Generic.HashSet[string]]::new([StringComparer]::Ordinal)
    foreach ($name in 'riido.exe','riido-cli-auth-helper.exe','WINDOWS_RELEASE.psd1','VERSION','LICENSE','NOTICE.md',
                      'windows-custody/Register-RiidoCliCustody.ps1','windows-custody/README.md') {
        [void]$remaining.Add($name)
    }
    foreach ($entry in $Zip.Entries) {
        if (-not $remaining.Remove($entry.FullName) -or $entry.Length -le 0 -or $entry.Length -gt 512MB) {
            throw 'Invalid Windows ZIP entry'
        }
    }
    if ($remaining.Count) { throw 'Invalid Windows ZIP inventory' }
}
