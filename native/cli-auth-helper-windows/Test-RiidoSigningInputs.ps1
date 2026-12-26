#Requires -Version 7.1
[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidateSet('amd64','arm64',IgnoreCase=$false)][string]$Arch,
    [Parameter(Mandatory)][ValidatePattern('^[0-9a-f]{40}\z')][string]$Revision,
    [Parameter(Mandatory)][string]$InputDirectory
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/release-policy.ps1"

# Read both files without running them or accessing any signing service.
foreach ($name in 'riido','riido-cli-auth-helper') {
    $path = Join-Path $InputDirectory "${name}_windows_${Arch}.exe"
    Assert-WindowsBuild $path $name $Arch $Revision
}
Write-Output "Windows $Arch CLI and helper build metadata verified before signing."
