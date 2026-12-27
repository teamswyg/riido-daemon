#Requires -Version 7.1
# Faults are confined to a disposable copy beside the extracted CI installer.
# Keep the normal verification, publication and cleanup paths in both cases.
param(
    [ValidateSet('copy','publish')][string]$Stage,
    [string]$Register, [hashtable]$Pins, $Registry
)
$ErrorActionPreference = 'Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'Requires a disposable Windows job.'
}
$lines = @(Get-Content -LiteralPath $Register)
$statement = if ($Stage -eq 'copy') {
    'Copy-Item -LiteralPath (Join-Path $source $name) -Destination $destination'
} else {
    '$key.SetValue(''Directory'',$record,[Microsoft.Win32.RegistryValueKind]::Binary)'
}
$index = @(for ($i = 0; $i -lt $lines.Count; $i++) {
    if ($lines[$i].Trim() -ceq $statement) { $i }
})
if ($index.Count -ne 1) { throw "Missing or ambiguous $Stage interruption point." }
$lines[$index[0]] += "`n        throw 'Fixture interruption after $Stage'"
$fixture = Join-Path (Split-Path -Parent $Register) ("fault-" + [guid]::NewGuid().ToString('N') + '.ps1')
$programs = [Environment]::GetFolderPath([Environment+SpecialFolder]::ProgramFiles)
function Get-PairDirectories {
    Get-ChildItem -LiteralPath $programs -Directory -Filter 'Riido CLI Custody *' | ForEach-Object FullName
}
$before = [Convert]::ToBase64String($Registry.GetValue('Directory'))
$prior = @(Get-PairDirectories)
try {
    Set-Content -LiteralPath $fixture -Value $lines -Encoding utf8BOM
    try {
        & $fixture @Pins | Out-Null
        throw 'Fault did not fire.'
    } catch {
        if ($_.Exception.Message -cne "Fixture interruption after $Stage") { throw }
    }
} finally { Remove-Item -LiteralPath $fixture -Force }

$current = $Registry.GetValue('Directory')
$same = [Convert]::ToBase64String($current) -ceq $before
$after = @(Get-PairDirectories)
$added = @($after | Where-Object { $_ -notin $prior })
if ($after.Count -ne $prior.Count + $added.Count) { throw 'Removed a prior installation.' }
if ($Stage -eq 'copy') {
    if (-not $same -or $added.Count -ne 0) { throw 'Partial copy changed registration or left a staging directory.' }
    Write-Host 'Interrupted copy removed the partial pair and kept the active registration.'
    return
}

if ($same -or $added.Count -ne 1 -or $current.Length -le 66) { throw 'Published directory lost during interruption.' }
$dir = [Text.UTF8Encoding]::new($false,$true).GetString($current,66,$current.Length-66)
if ($dir -cne $added[0] -or
    (Get-FileHash -LiteralPath (Join-Path $dir 'riido.exe')).Hash -ne $Pins.CliSha256 -or
    (Get-FileHash -LiteralPath (Join-Path $dir 'riido-cli-auth-helper.exe')).Hash -ne $Pins.HelperSha256) {
    throw 'Active registration no longer selects the intact verified pair.'
}
Write-Host 'Interrupted publication kept the selected CLI and helper intact.'
return (Join-Path $dir 'riido.exe')
