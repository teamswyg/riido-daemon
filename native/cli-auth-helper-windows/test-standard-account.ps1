#Requires -Version 7.1
param(
    [Parameter(Mandatory)][string]$Installed,
    [Parameter(Mandatory)][ValidateSet('amd64','arm64')][string]$Arch
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if (-not $IsWindows -or $env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    $env:RUNNER_OS -ne 'Windows' -or $env:GITHUB_JOB -ne 'windows-native-ipc') {
    throw 'Requires the disposable native Windows CI job.'
}
$dir = Split-Path -Parent $Installed
$root = [Environment]::GetFolderPath([Environment+SpecialFolder]::ProgramFiles)
if ([IO.Path]::GetDirectoryName($dir) -ne $root -or [IO.Path]::GetFileName($dir) -notmatch '^Riido CLI Custody [0-9a-f]{32}$' -or
    $Installed -ne (Join-Path $dir 'riido.exe') -or -not (Test-Path -LiteralPath $Installed -PathType Leaf)) {
    throw 'Expected the isolated CI installation.'
}

# The disposable user is unrelated to any Riido account. Never put a password
# on the command line, in the environment, in a file or in test output.
$name = 'riido' + [Guid]::NewGuid().ToString('N').Substring(0,14)
$password = [Security.SecureString]::new()
$user = $null
$child = $null
$check = Join-Path $dir 'standard-account-check.ps1'
[IO.File]::Copy((Join-Path $PSScriptRoot 'standard-account-check.ps1'),$check,$false)
try {
    foreach ($pool in 'ABCDEFGHIJKLMNOPQRSTUVWXYZ','abcdefghijklmnopqrstuvwxyz','0123456789','!#%+-=') {
        foreach ($i in 1..10) { $password.AppendChar($pool[[Security.Cryptography.RandomNumberGenerator]::GetInt32($pool.Length)]) }
    }
    $password.MakeReadOnly()
    $user = New-LocalUser -Name $name -Password $password -AccountExpires (Get-Date).AddMinutes(15)
    $users = [Security.Principal.SecurityIdentifier]::new('S-1-5-32-545')
    if ((Get-LocalGroupMember -SID $users).SID.Value -notcontains $user.SID.Value) {
        Add-LocalGroupMember -SID $users -Member $user
    }
    $start = [Diagnostics.ProcessStartInfo]::new()
    $start.FileName = Join-Path $PSHOME 'pwsh.exe'
    $start.UseShellExecute = $false
    $start.WorkingDirectory = $dir
    $start.UserName = $name
    $start.Domain = '.'
    $start.Password = $password
    $start.LoadUserProfile = $true
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    foreach ($arg in '-NoLogo','-NoProfile','-NonInteractive','-File',$check,'-ExpectedSid',$user.SID.Value,'-Arch',$Arch) {
        $start.ArgumentList.Add($arg)
    }
    $child = [Diagnostics.Process]::Start($start)
    $output = $child.StandardOutput.ReadToEndAsync()
    $errors = $child.StandardError.ReadToEndAsync()
    if (-not $child.WaitForExit(90000)) {
        $child.Kill($true)
        throw 'Timed out waiting for the standard account check.'
    }
    $message = $output.GetAwaiter().GetResult().Trim()
    if ($child.ExitCode -ne 0 -or $message -cne 'standard-user-ok' -or $errors.GetAwaiter().GetResult()) {
        if ($message -cmatch '^failed-(identity|profile|registration|command|version|status-[12])$') { throw $message }
        throw "Standard account check failed with exit code $($child.ExitCode)."
    }
} finally {
    if ($child) { $child.Dispose() }
    $password.Dispose()
    if ($user) { Remove-LocalUser -SID $user.SID }
    Remove-Item -LiteralPath $check -Force
}
Write-Output "Standard Windows user on $Arch verified the registered CLI version and two local status reads. Temporary user removed."
