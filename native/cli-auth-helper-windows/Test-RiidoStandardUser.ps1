#Requires -Version 7.1
[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidateSet('amd64','arm64')][string]$Arch,
    [Parameter(Mandatory)][ValidatePattern('^v[0-9][0-9A-Za-z.+_-]*$')][string]$Version,
    [Parameter(Mandatory)][ValidatePattern('^[0-9a-f]{40}$')][string]$Revision,
    [Parameter(Mandatory)][ValidatePattern('^[0-9a-fA-F]{64}$')][string]$PublisherCertificateSha256,
    [Parameter(Mandatory)][string]$Manifest
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if (-not $IsWindows -or $env:GITHUB_ACTIONS) { throw 'Requires a Windows user session outside hosted CI' }
. "$PSScriptRoot/WindowsEvidence.ps1"
$native = if ($Arch -eq 'amd64') { 'X64' } else { 'Arm64' }
if ([Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString() -ne $native -or
    [Runtime.InteropServices.RuntimeInformation]::ProcessArchitecture.ToString() -ne $native) { throw 'Require native PowerShell' }
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
try {
    $principal = [Security.Principal.WindowsPrincipal]::new($identity)
    # Reject filtered administrator tokens as well as an elevated console.
    if ($identity.IsSystem -or $identity.Groups.Value -contains 'S-1-5-32-544' -or $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator) -or
        -not [Environment]::UserInteractive) { throw 'Use an interactive non-elevated shell' }
} finally { $identity.Dispose() }
function Confirm-Publisher([string]$Path) {
    $item = Get-Item -LiteralPath $Path
    if ($item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Unexpected file type' }
    $sign = Get-AuthenticodeSignature -LiteralPath $Path
    if ($sign.Status -ne 'Valid' -or $null -eq $sign.SignerCertificate -or $null -eq $sign.TimeStamperCertificate -or
        $sign.SignerCertificate.GetCertHashString([Security.Cryptography.HashAlgorithmName]::SHA256) -ne $PublisherCertificateSha256) {
        throw 'Publisher not verified'
    }
}
if ([IO.Path]::GetFileName($Manifest) -cne 'WINDOWS_RELEASE.psd1') { throw 'Unexpected manifest' }
$Manifest = (Get-Item -LiteralPath $Manifest).FullName
$before = (Get-FileHash -LiteralPath $Manifest -Algorithm SHA256).Hash
Confirm-Publisher $Manifest
$release = Import-PowerShellDataFile -LiteralPath $Manifest
if ((Get-FileHash -LiteralPath $Manifest -Algorithm SHA256).Hash -ne $before) { throw 'Manifest changed' }
$key = [Microsoft.Win32.Registry]::LocalMachine.OpenSubKey('SOFTWARE\Riido\CLI Custody\v1',$false)
if ($null -eq $key) { throw 'No machine registration' }
try {
    if ($key.GetValueKind('Directory') -ne [Microsoft.Win32.RegistryValueKind]::Binary) { throw 'Unexpected registration type' }
    $record = Read-RiidoRecord $key.GetValue('Directory')
} finally { $key.Dispose() }
Confirm-RiidoRecord $record $release $Arch $Version $Revision
$root = [Environment]::GetFolderPath([Environment+SpecialFolder]::ProgramFiles)
$dir = [IO.Path]::GetFullPath($record.Directory)
if ([IO.Path]::GetDirectoryName($dir) -ne $root -or [IO.Path]::GetFileName($dir) -notmatch '^Riido CLI Custody [0-9a-f]{32}$' -or
    ((Get-Item -LiteralPath $dir).Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Nonstandard registration location' }
foreach ($name in 'riido.exe','riido-cli-auth-helper.exe') {
    $file = Join-Path $dir $name
    Confirm-Publisher $file
    Confirm-NativeImage $file $Arch
    $expected = if ($name -eq 'riido.exe') { $record.CliSha256 } else { $record.HelperSha256 }
    if ((Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash -ne $expected) { throw 'Installed file mismatch' }
}
$resolved = Get-Command riido -ErrorAction Stop
if ($resolved.CommandType -ne 'Application' -or $resolved.Source -ne (Join-Path $dir 'riido.exe')) {
    throw 'Shell command differs from the registered CLI. No PATH changes applied.'
}
[ordered]@{arch=$Arch;version=$Version;revision=$Revision;nonElevated=$true;publisherAndHashes=$true;
    commandResolution=$true;executed=$false;authenticated=$false} | ConvertTo-Json -Compress
