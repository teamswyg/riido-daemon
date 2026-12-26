#Requires -Version 7.1
# Exercise only the read-only selector. The administrator entry point is tested on hosted Windows.
$ErrorActionPreference = 'Stop'
$scriptPath = Join-Path $PSScriptRoot '../../packaging/windows-cli-custody/Register-RiidoCliCustody.ps1'
$tokens = $null
$errors = $null
$tree = [Management.Automation.Language.Parser]::ParseFile($scriptPath, [ref]$tokens, [ref]$errors)
if ($errors.Count) { throw $errors[0] }
$selector = $tree.Find({
    param($node)
    $node -is [Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq 'Find-MatchingInstallation'
}, $false)
if (-not $selector) { throw 'Registration has no matching-pair selector.' }
$selectPair = $selector.Body.GetScriptBlock()
$programs = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString('N'))
$dir = Join-Path $programs ('Riido CLI Custody ' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $dir -Force | Out-Null
try {
    $names = @('riido.exe','riido-cli-auth-helper.exe')
    $pins = @{}
    foreach ($name in $names) {
        $file = Join-Path $dir $name
        [IO.File]::WriteAllText($file, $name)
        $pins[$name] = (Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash
    }
    $header = [byte[]](@(0,1) + [Convert]::FromHexString($pins[$names[0]]) + [Convert]::FromHexString($pins[$names[1]]))
    $path = [Text.Encoding]::UTF8.GetBytes($dir)
    $record = [byte[]]($header + $path)
    if ((& $selectPair $record $programs $pins) -cne (Join-Path $dir 'riido.exe')) { throw 'Healthy pair moved.' }
    foreach ($bad in @($path, $header, ([byte[]]($record + @(0))), ([byte[]](@(0,2) + $record[2..($record.Length-1)])))) {
        if (& $selectPair $bad $programs $pins) { throw 'Invalid record reused.' }
    }
    if (& $selectPair $record ([IO.Path]::GetTempPath()) $pins) { throw 'Wrong root reused.' }
    foreach ($name in $names) {
        $other = $pins.Clone()
        $other[$name] = '0' * 64
        if (& $selectPair $record $programs $other) { throw 'Wrong pair reused.' }
        $file = Join-Path $dir $name
        [IO.File]::WriteAllText($file, 'changed')
        if (& $selectPair $record $programs $pins) { throw 'Damaged image reused.' }
        Remove-Item -LiteralPath $file
        if (& $selectPair $record $programs $pins) { throw 'Incomplete pair reused.' }
        [IO.File]::WriteAllText($file, $name)
    }
} finally { Remove-Item -LiteralPath $programs -Recurse -Force }
Write-Output 'Repeat-install selection passed for healthy, legacy, invalid, changed and missing pairs.'

$command = Get-Command $scriptPath
if (-not ($command.ParameterSets | Where-Object Name -eq Session).Parameters.Name.Contains('OpenShell') -or
    ($command.ParameterSets | Where-Object Name -eq Register).Parameters.Name.Contains('OpenShell')) {
    throw 'Shell launch must be session-only.'
}
$pathSelector = $tree.Find({
    param($node)
    $node -is [Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq 'Get-SessionCliPath'
}, $false)
if (-not $pathSelector) { throw 'Missing session PATH builder.' }
Set-Item Function:Get-SessionCliPath $pathSelector.Body.GetScriptBlock()
$session = $tree.Find({
    param($node)
    $node -is [Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq 'Set-SessionCliPath'
}, $false)
if (-not $session) { throw 'Missing standard user session selector.' }
$use = $session.Body.GetScriptBlock()
& {
    $saved = $env:Path
    try {
        function Get-Command { [pscustomobject]@{CommandType='Application'; Source=$expectedCli} }
        $expectedCli = Join-Path $programs 'riido.exe'
        $env:Path = 'Old;Other'
        if ((Get-SessionCliPath $expectedCli) -cne "$programs;Old;Other" -or $env:Path -cne 'Old;Other') {
            throw 'Building child PATH modified caller PATH.'
        }
        foreach ($attempt in 1,2) {
            & $use $expectedCli
            if ($env:Path -cne "$programs;Old;Other") { throw 'Session selection changed unrelated PATH entries.' }
        }
        $env:Path = 'Old;Other'
        $blocked = $false
        try { & $use (Join-Path $dir 'riido.exe') } catch { $blocked = $true }
        if (-not $blocked -or $env:Path -cne 'Old;Other') { throw 'Shadowed command did not restore PATH.' }
    } finally { $env:Path = $saved }
}
Write-Output 'Session PATH logic passed for selection, repeat and rollback.'
