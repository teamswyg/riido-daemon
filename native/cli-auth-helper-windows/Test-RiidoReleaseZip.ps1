#Requires -Version 7.1
[CmdletBinding()]
param(
  [Parameter(Mandatory)][string]$Archive,
  [Parameter(Mandatory)][ValidatePattern('^[0-9a-fA-F]{64}$')][string]$ArchiveSha256,
  [Parameter(Mandatory)][ValidatePattern('^[0-9a-fA-F]{64}$')][string]$RegistrationSha256,
  [Parameter(Mandatory)][ValidateSet('amd64','arm64')][string]$Arch,
  [Parameter(Mandatory)][ValidatePattern('^v[0-9][0-9A-Za-z.+_-]*$')][string]$Version,
  [Parameter(Mandatory)][ValidatePattern('^[0-9a-f]{40}$')][string]$Revision,
  [Parameter(Mandatory)][ValidatePattern('^[0-9a-fA-F]{64}$')][string]$PublisherCertificateSha256,
  [switch]$RegistrationParameters
)
$ErrorActionPreference='Stop'
Set-StrictMode -Version Latest
if (-not $IsWindows) { throw 'Windows Authenticode verification required' }
. "$PSScriptRoot/WindowsEvidence.ps1"

. "$PSScriptRoot/release-archive.ps1"
$PackageDirectory = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $PackageDirectory | Out-Null
try {
    # Keep one read-only handle from digest check through extraction.
    $stream = [IO.File]::OpenRead((Get-Item -LiteralPath $Archive).FullName)
    try {
        if ((Get-FileHash -InputStream $stream -Algorithm SHA256).Hash -ne $ArchiveSha256) {
            throw 'Archive differs from the approved digest'
        }
        $stream.Position = 0
        $zip = [IO.Compression.ZipArchive]::new($stream, 'Read', $true)
        try {
            Confirm-ArchiveLayout $zip
            [IO.Compression.ZipFileExtensions]::ExtractToDirectory($zip, $PackageDirectory)
        } finally { $zip.Dispose() }
    } finally { $stream.Dispose() }

    $registration = Join-Path $PackageDirectory 'windows-custody/Register-RiidoCliCustody.ps1'
    if ((Get-FileHash -LiteralPath $registration -Algorithm SHA256).Hash -ne $RegistrationSha256) {
        throw 'Registration tool differs from approved release'
    }
    if ((Get-Content -LiteralPath (Join-Path $PackageDirectory 'VERSION') -Raw).Trim() -cne $Version) {
        throw 'Version file differs from release'
    }
    foreach ($image in 'riido.exe','riido-cli-auth-helper.exe') {
        Confirm-NativeImage (Join-Path $PackageDirectory $image) $Arch
    }
    $pins=@{}
    foreach ($name in 'WINDOWS_RELEASE.psd1','riido.exe','riido-cli-auth-helper.exe') {
      $file = Join-Path $PackageDirectory $name
      $item = Get-Item -LiteralPath $file
      if ($item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Invalid file type' }
      $sig=Get-AuthenticodeSignature -LiteralPath $file
      if ($sig.Status -ne 'Valid' -or $null -eq $sig.SignerCertificate -or $null -eq $sig.TimeStamperCertificate -or
          $sig.SignerCertificate.GetCertHashString([Security.Cryptography.HashAlgorithmName]::SHA256) -ne $PublisherCertificateSha256) {
          throw 'Signature or publisher mismatch'
      }
      $pins[$name]=(Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash
    }
    $manifest=Import-PowerShellDataFile -LiteralPath (Join-Path $PackageDirectory 'WINDOWS_RELEASE.psd1')
    $verified = Get-RiidoRegistrationParameters $PublisherCertificateSha256 $pins $manifest $Arch $Version $Revision
    foreach ($name in $pins.Keys) {
      if ((Get-FileHash -LiteralPath (Join-Path $PackageDirectory $name) -Algorithm SHA256).Hash -ne $pins[$name]) {
        throw 'Input changed during validation'
      }
    }
} finally { Remove-Item -LiteralPath $PackageDirectory -Recurse -Force }

# Return no digests until the last check and temporary directory cleanup succeed.
if ($RegistrationParameters) { return $verified }
Write-Output 'Verified publisher and signed release pair'
