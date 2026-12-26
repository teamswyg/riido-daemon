#Requires -Version 7.1
param([string]$Register, [string]$Pin, [string]$CliHash, [string]$HelperHash, $Registry, [string]$Legacy)
$ErrorActionPreference = 'Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'Requires a disposable Windows job.'
}
$install = {
    param($script,$publisher,$cli,$helper)
    & $script -PublisherCertificateSha256 $publisher -CliSha256 $cli -HelperSha256 $helper
}
$arguments = @($Register,$Pin,$CliHash,$HelperHash)
$programs = [Environment]::GetFolderPath([Environment+SpecialFolder]::ProgramFiles)
function Get-PairPaths {
    Get-ChildItem -LiteralPath $programs -Directory -Filter 'Riido CLI Custody *' | ForEach-Object FullName
}
$before = @(Get-PairPaths)
$prior = [Convert]::ToBase64String($Registry.GetValue('Directory'))

# A different installer holding the lock must not retire the old pair.
$gate = [Threading.Mutex]::new($true, 'Global\Riido.CliCustody.Register.v1')
$blocked = $null
try {
    $blocked = Start-Job -ArgumentList $arguments -ScriptBlock {
        param($script,$publisher,$cli,$helper)
        try {
            & $script -PublisherCertificateSha256 $publisher -CliSha256 $cli -HelperSha256 $helper
        } catch {
            if ($_.Exception.Message -cne 'Another CLI registration is in progress. Retry when it finishes.') { throw }
            return 'deferred'
        }
    }
    $result = @($blocked | Wait-Job -Timeout 60 | Receive-Job -ErrorAction Stop)
    if ($result.Count -ne 1 -or $result[0] -cne 'deferred' -or
        [Convert]::ToBase64String($Registry.GetValue('Directory')) -cne $prior -or
        (Compare-Object $before @(Get-PairPaths))) {
        throw 'Busy installer failed to preserve the legacy pair or remove unpublished files.'
    }
    Write-Host 'Busy installer timed out without changing registration or leaving a partial pair.'
} finally {
    $gate.ReleaseMutex()
    $gate.Dispose()
    if ($blocked) { $blocked | Remove-Job -Force }
}

# Both processes upgrade from one legacy registration. Both returned paths
# must be usable after the last registry write.
$jobs = @()
try {
    foreach ($attempt in 1,2) {
        $jobs += Start-Job -ScriptBlock $install -ArgumentList $arguments
    }
    $same = @($jobs | Wait-Job -Timeout 60 | Receive-Job -ErrorAction Stop)
    if ($same.Count -ne 2 -or $same[0] -cne $same[1] -or $same[0] -eq $Legacy) {
        throw 'Same-package registration did not converge on one new path.'
    }
    $savedPath = $env:Path
    try { $shared = & $Register -UseRegisteredCli } finally { $env:Path = $savedPath }
    $expected = $before + @(Split-Path -Parent $shared)
    if ($shared -cne $same[0] -or (Compare-Object $expected @(Get-PairPaths))) {
        throw 'Concurrent installers returned a retired path or left a duplicate pair.'
    }
    Write-Host 'Concurrent registration returned the same verified CLI to both installers.'
    return $shared
} finally {
    $jobs | Remove-Job -Force
}
