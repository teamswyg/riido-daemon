#Requires -Version 7.1
# Runs only inside test-registration.ps1 on a disposable hosted Windows runner.
param([string]$RegistrationScript, [string]$Retired, [string]$Current)
$ErrorActionPreference = 'Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or -not $IsWindows) { throw 'Requires disposable Windows runner.' }
$before = $env:Path
try {
    $env:Path = (Split-Path -Parent $Retired) + ';' + $before
    $old = $env:Path
    if ((Get-Command riido).Source -ne $Retired) { throw 'Expected the previous version first on PATH.' }
    $machine = [Environment]::GetEnvironmentVariable('Path','Machine')
    $user = [Environment]::GetEnvironmentVariable('Path','User')
    $key = [Microsoft.Win32.Registry]::LocalMachine.OpenSubKey('SOFTWARE\Riido\CLI Custody\v1', $false)
    try {
        $record = [Convert]::ToBase64String($key.GetValue('Directory'))
        $mixed = $false
        try {
            & $RegistrationScript -UseRegisteredCli -PublisherCertificateSha256 ('a' * 64) -CliSha256 ('b' * 64) -HelperSha256 ('c' * 64) | Out-Null
        } catch [Management.Automation.ParameterBindingException] { $mixed = $true }
        if (-not $mixed -or $env:Path -cne $old) { throw 'Administrator and session arguments were not isolated.' }
        & {
            Set-Alias -Name riido -Value Get-Date -Scope Local
            $blocked = $false
            try { & $RegistrationScript -UseRegisteredCli | Out-Null } catch { $blocked = $true }
            if (-not $blocked -or $env:Path -cne $old) { throw 'Shadowed command changed PATH.' }
        }
        & "$PSScriptRoot/test-fresh-shell.ps1" $RegistrationScript $Current
        if ($env:Path -cne $old) { throw 'Independent terminal changed parent PATH.' }
        Write-Host 'Fresh shell selected the registered CLI over a retired path and checked empty local status.'
        foreach ($attempt in 1,2) {
            $selected = & $RegistrationScript -UseRegisteredCli
            if ($selected -ne $Current -or (Get-Command riido).Source -ne $Current -or
                $env:Path -cne ((Split-Path -Parent $Current) + ';' + $old)) { throw 'Wrong session CLI or duplicate PATH entry.' }
        }
        $pwsh = Join-Path $PSHOME 'pwsh.exe'
        $resolved = & $pwsh -NoProfile -NonInteractive -Command '(Get-Command riido -ErrorAction Stop).Source'
        if ($LASTEXITCODE -ne 0 -or $resolved -ne $Current) { throw 'Child terminal resolved another release.' }
        $status = & riido auth status --json | ConvertFrom-Json
        if ($LASTEXITCODE -ne 0 -or $status.data.user_credential -ne 'absent' -or $status.data.api_verification -ne 'not_checked') {
            throw 'Shell CLI did not use the registered pair.'
        }
        if ($machine -cne [Environment]::GetEnvironmentVariable('Path','Machine') -or
            $user -cne [Environment]::GetEnvironmentVariable('Path','User') -or
            $record -cne [Convert]::ToBase64String($key.GetValue('Directory'))) { throw 'Persistent state changed.' }
    } finally { $key.Dispose() }
} finally { $env:Path = $before }
Write-Output 'Session CLI selection passed for stale PATH, alias, repeat, child shell and isolated auth status.'
