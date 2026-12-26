#Requires -Version 7.1
[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidateSet('amd64','arm64')][string]$Arch,
    [Parameter(Mandatory)][ValidatePattern('^v[0-9][0-9A-Za-z.+_-]*$')][string]$Version,
    [Parameter(Mandatory)][ValidatePattern('^[a-fA-F0-9]{64}$')][string]$Publisher,
    [Parameter(Mandatory)][string]$InputDirectory,
    [Parameter(Mandatory)][string]$OutputDirectory
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/../native/cli-auth-helper-windows/release-policy.ps1"
$revision = (git rev-parse HEAD)
if ($LASTEXITCODE -ne 0) { throw 'Cannot determine the checked out release commit.' }
function Assert-Publisher($path) {
    $signature = Get-AuthenticodeSignature -LiteralPath $path
    if ($signature.Status -ne 'Valid' -or $null -eq $signature.SignerCertificate -or
        $signature.SignerCertificate.GetCertHashString([Security.Cryptography.HashAlgorithmName]::SHA256) -ne $Publisher) {
        throw "Invalid Authenticode signature or release publisher for $(Split-Path -Leaf $path)."
    }
    Assert-ReleaseTimestamp $signature $Version
}
$package = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $package | Out-Null
try {
    $manifest = Join-Path $package 'WINDOWS_RELEASE.psd1'
    Copy-Item -LiteralPath (Join-Path $InputDirectory "riido-release_windows_${Arch}.psd1") -Destination $manifest
    Assert-Publisher $manifest
    $record = Import-PowerShellDataFile -LiteralPath $manifest
    if ($record.Version -cne $Version -or $record.Revision -cne $revision -or $record.Arch -cne $Arch) {
        throw 'The signed manifest does not identify this release.'
    }
    $images = @{
        'riido' = @{ Hash=$record.CliSha256; Package='cmd/riido' }
        'riido-cli-auth-helper' = @{ Hash=$record.HelperSha256; Package='cmd/riido-windows-custody' }
    }
    foreach ($name in $images.Keys) {
        $file = Join-Path $package "${name}.exe"
        Copy-Item -LiteralPath (Join-Path $InputDirectory "${name}_windows_${Arch}.exe") -Destination $file
        Assert-Publisher $file
        $hash = (Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash
        if ($hash -ne $images[$name].Hash) { throw "Wrong signed image digest for $name." }
        $info = go version -m -json $file | ConvertFrom-Json
        if ($LASTEXITCODE -ne 0 -or $info.Path -cne ('github.com/teamswyg/riido-daemon/' + $images[$name].Package)) { throw "Wrong Go image for $name." }
        $settings = @{}
        foreach ($item in $info.Settings) { $settings[$item.Key] = $item.Value }
        if ($settings['GOARCH'] -cne $Arch -or $settings['GOOS'] -cne 'windows' -or
            $settings['vcs.revision'] -cne $revision -or $settings['vcs.modified'] -cne 'false') { throw "Wrong source or architecture for $name." }
    }
    Copy-RegistrationFiles (Join-Path $package 'windows-custody') $revision
    Copy-Item -LiteralPath 'LICENSE','NOTICE.md' -Destination $package
    [IO.File]::WriteAllText((Join-Path $package 'VERSION'), "$Version`n")
    New-Item -ItemType Directory -Path $OutputDirectory -Force | Out-Null
    $archive = Join-Path $OutputDirectory "riido-daemon_windows_${Arch}.zip"
    $staged = Join-Path $OutputDirectory ("temp-" + [guid]::NewGuid().ToString('N') + ".zip")
    try {
        [IO.Compression.ZipFile]::CreateFromDirectory($package, $staged)
        [IO.File]::Move($staged,$archive,$true)
    } finally { if (Test-Path $staged) { Remove-Item -LiteralPath $staged } }
} finally { Remove-Item -LiteralPath $package -Recurse -Force }
