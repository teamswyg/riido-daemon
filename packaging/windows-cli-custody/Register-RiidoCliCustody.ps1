#Requires -RunAsAdministrator
#Requires -Version 7.1
[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidatePattern('^[a-fA-F0-9]{64}$')][string]$PublisherCertificateSha256,
    [Parameter(Mandatory)][ValidatePattern('^[a-fA-F0-9]{64}$')][string]$CliSha256,
    [Parameter(Mandatory)][ValidatePattern('^[a-fA-F0-9]{64}$')][string]$HelperSha256
)
$ErrorActionPreference = 'Stop'
if (-not [Environment]::Is64BitProcess) { throw 'Use native 64-bit PowerShell.' }
# Reuse only an intact pair that was already published by this installer.
# A malformed or older record is not a shortcut around normal registration.
function Find-MatchingInstallation {
    param($Record, [string]$Root, [hashtable]$Pins)
    if ($Record -isnot [byte[]] -or $Record.Length -le 66 -or $Record[0] -ne 0 -or $Record[1] -ne 1) { return }
    if ([Convert]::ToHexString($Record,2,32) -ne $Pins['riido.exe'] -or
        [Convert]::ToHexString($Record,34,32) -ne $Pins['riido-cli-auth-helper.exe']) { return }
    try {
        $dir = [Text.UTF8Encoding]::new($false,$true).GetString($Record,66,$Record.Length-66)
        if ([IO.Path]::GetDirectoryName($dir) -ne $Root -or
            [IO.Path]::GetFileName($dir) -cnotmatch '^Riido CLI Custody [0-9a-f]{32}\z') { return }
        $folderInfo = Get-Item -LiteralPath $dir -ErrorAction Stop
        if (-not $folderInfo.PSIsContainer -or ($folderInfo.Attributes -band [IO.FileAttributes]::ReparsePoint)) { return }
        foreach ($name in $Pins.Keys) {
            $file = Join-Path $dir $name
            $item = Get-Item -LiteralPath $file -ErrorAction Stop
            if ($item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { return }
            if ((Get-FileHash -LiteralPath $file -Algorithm SHA256 -ErrorAction Stop).Hash -ne $Pins[$name]) { return }
        }
        return (Join-Path $dir 'riido.exe')
    } catch { return }
}

$programs = [Environment]::GetFolderPath([Environment+SpecialFolder]::ProgramFiles)
$source = Split-Path -Parent $PSScriptRoot
# A fresh directory under Program Files inherits the administrator-owned ACL.
# Validate both copied images there before replacing the active registration.
$folder = Join-Path $programs ('Riido CLI Custody ' + [Guid]::NewGuid().ToString('N'))
New-Item -Type Directory -Path $folder -ErrorAction Stop | Out-Null
$published = $false
try {
    $names = @{'riido.exe' = $CliSha256; 'riido-cli-auth-helper.exe' = $HelperSha256}
    foreach ($name in $names.Keys) {
        $destination = Join-Path $folder $name
        Copy-Item -LiteralPath (Join-Path $source $name) -Destination $destination
        $signature = Get-AuthenticodeSignature -LiteralPath $destination
        if ($signature.Status -ne 'Valid' -or $null -eq $signature.SignerCertificate) { throw "Invalid Authenticode signature for $name." }
        $cert = $signature.SignerCertificate.GetCertHashString([Security.Cryptography.HashAlgorithmName]::SHA256)
        $hash = (Get-FileHash -LiteralPath $destination -Algorithm SHA256).Hash
        if ($cert -ne $PublisherCertificateSha256 -or $hash -ne $names[$name]) { throw "Release identity mismatch for $name." }
    }
    # REG_BINARY layout: NUL, format v1, CLI SHA-256, helper SHA-256, UTF-8 directory.
    # The previous installer stored the raw directory in this same value, so a
    # legacy reader also stops trusting its old image as soon as we publish.
    $record = [byte[]](@(0,1) + [Convert]::FromHexString($CliSha256) +
                       [Convert]::FromHexString($HelperSha256) + [Text.Encoding]::UTF8.GetBytes($folder))
    $key = [Microsoft.Win32.Registry]::LocalMachine.CreateSubKey('SOFTWARE\Riido\CLI Custody\v1')
    try {
        # Both incoming signatures and hashes have passed. Do not retire an
        # identical installation that existing shells and active work rely on.
        $current = $key.GetValue('Directory', $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
        $existing = Find-MatchingInstallation $current $programs $names
        if ($existing) {
            return $existing
        }
        $key.SetValue('Directory',$record,[Microsoft.Win32.RegistryValueKind]::Binary)
        $published = $true
        $key.Flush()
    } finally { $key.Dispose() }
} finally {
    if (-not $published) { Remove-Item -LiteralPath $folder -Recurse -Force }
}
Write-Output (Join-Path $folder 'riido.exe')
