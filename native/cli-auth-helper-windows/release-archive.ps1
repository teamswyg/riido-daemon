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

# Map verified inputs to the installer's fixed schema. Never splat the manifest.
function Get-RiidoRegistrationParameters {
    param([string]$Publisher,[hashtable]$Observed,[hashtable]$Manifest,
          [string]$Arch,[string]$Version,[string]$Revision)
    foreach ($digest in $Publisher,$Observed['riido.exe'],$Observed['riido-cli-auth-helper.exe']) {
        if ($digest -isnot [string] -or $digest -notmatch '^[0-9a-f]{64}\z') {
            throw 'Missing or invalid registration digest'
        }
    }
    $result = @{
        PublisherCertificateSha256 = $Publisher
        CliSha256 = $Observed['riido.exe']
        HelperSha256 = $Observed['riido-cli-auth-helper.exe']
    }
    Confirm-RiidoRecord $result $Manifest $Arch $Version $Revision
    return $result
}
