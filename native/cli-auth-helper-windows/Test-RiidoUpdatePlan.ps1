#Requires -Version 7.1
[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidateSet('amd64','arm64')][string]$Arch,
    [Parameter(Mandatory)][hashtable]$Candidate,
    [Parameter(Mandatory)][hashtable]$Rollback
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

# Only take explicit release fields. Never forward arbitrary PowerShell options.
function Copy-Approval([hashtable]$Record) {
    $fields = 'Archive','ArchiveSha256','RegistrationSha256','PublisherCertificateSha256','Arch','Version','Revision'
    if ($Record.Count -ne $fields.Count) { throw 'Invalid release record' }
    $copy = @{}
    foreach ($key in $fields) {
        $value = $Record[$key]
        if ($value -isnot [string] -or [string]::IsNullOrWhiteSpace($value)) { throw 'Invalid release record' }
        $copy[$key] = $value
    }
    if ($copy.Arch -cne $Arch) { throw 'Unexpected architecture' }
    return $copy
}

function Read-VerifiedPair([hashtable]$Approval) {
    $pair = & "$PSScriptRoot/Test-RiidoReleaseZip.ps1" @Approval -RegistrationParameters
    if ($pair -isnot [hashtable] -or $pair.Count -ne 3) { throw 'Incomplete ZIP verification' }
    foreach ($key in 'PublisherCertificateSha256','CliSha256','HelperSha256') {
        if ($pair[$key] -isnot [string] -or $pair[$key] -notmatch '^[0-9a-f]{64}\z') {
            throw 'Incomplete ZIP verification'
        }
    }
    if ($pair.PublisherCertificateSha256 -ne $Approval.PublisherCertificateSha256) {
        throw 'Unexpected publisher'
    }
    return $pair
}

$nextRecord = Copy-Approval $Candidate
$previousRecord = Copy-Approval $Rollback
if ($nextRecord.ArchiveSha256 -eq $previousRecord.ArchiveSha256) { throw 'Duplicate ZIP digest' }
$nextPair = Read-VerifiedPair $nextRecord
$previousPair = Read-VerifiedPair $previousRecord
if ($nextPair.CliSha256 -eq $previousPair.CliSha256 -and $nextPair.HelperSha256 -eq $previousPair.HelperSha256) {
    throw 'Duplicate executable pair'
}
Write-Output "Verified distinct update and rollback packages for $Arch"
