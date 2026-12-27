#Requires -Version 7.1
# Run only from test-registration.ps1, with its temporary publisher and installation.
param($Package, $TempRoot, $Arch, $Certificate, $PublisherPin, $Registry, $Installed)
$ErrorActionPreference = 'Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'Requires a disposable Windows job.'
}
$other = if ($Arch -eq 'amd64') { 'arm64' } else { 'amd64' }
$source = Join-Path $TempRoot 'other.go'
$image = Join-Path $TempRoot 'other.exe'
Set-Content -LiteralPath $source -Value "package main`nfunc main() {}" -Encoding ascii
$prior = $env:GOARCH
try {
    $env:GOARCH = $other
    go build -trimpath -o $image $source
    if ($LASTEXITCODE -ne 0) { throw 'Failed to build opposite architecture fixture.' }
} finally { $env:GOARCH = $prior }
$signed = Set-AuthenticodeSignature -LiteralPath $image -Certificate $Certificate -HashAlgorithm SHA256
if ($signed.Status -ne 'Valid') { throw 'Failed to sign opposite architecture fixture.' }

$before = [Convert]::ToBase64String($Registry.GetValue('Directory'))
$programs = [Environment]::GetFolderPath([Environment+SpecialFolder]::ProgramFiles)
function Get-InstallFolders {
    (Get-ChildItem -LiteralPath $programs -Directory -Filter 'Riido CLI Custody *' |
        Sort-Object FullName | ForEach-Object FullName) -join '|'
}
$folders = Get-InstallFolders
foreach ($variant in 'cli','helper','both') {
    $dir = Join-Path $TempRoot "wrong-$variant"
    Copy-Item -LiteralPath $Package -Destination $dir -Recurse
    $cli = Join-Path $dir 'riido.exe'
    $helper = Join-Path $dir 'riido-cli-auth-helper.exe'
    if ($variant -ne 'helper') { Copy-Item -LiteralPath $image -Destination $cli -Force }
    if ($variant -ne 'cli') { Copy-Item -LiteralPath $image -Destination $helper -Force }
    $pins = @{
        PublisherCertificateSha256 = $PublisherPin
        CliSha256 = (Get-FileHash -LiteralPath $cli -Algorithm SHA256).Hash
        HelperSha256 = (Get-FileHash -LiteralPath $helper -Algorithm SHA256).Hash
    }
    $rejected = $false
    try {
        & (Join-Path $dir 'windows-custody/Register-RiidoCliCustody.ps1') @pins | Out-Null
    } catch {
        if ($_.Exception.Message -notlike 'Expected a native Windows executable*') { throw }
        $rejected = $true
    }
    if (-not $rejected -or [Convert]::ToBase64String($Registry.GetValue('Directory')) -cne $before -or
        (Get-InstallFolders) -cne $folders) {
        throw "Wrong-target $variant installation disturbed the active registration or file set."
    }
    $status = & $Installed auth status --json | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0 -or $status.data.user_credential -ne 'absent' -or $status.data.api_verification -ne 'not_checked') {
        throw "Existing CLI stopped working after rejecting $variant."
    }
}
Write-Output "Native $Arch rejected signed $other CLI, helper and pair with matching pins and retained the working installation."
