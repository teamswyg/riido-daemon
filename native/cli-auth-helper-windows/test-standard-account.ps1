#Requires -Version 7.1
param(
    [Parameter(Mandatory)][string]$Installed,
    [Parameter(Mandatory)][ValidateSet('amd64','arm64')][string]$Arch,
    [Parameter(Mandatory)][string]$Probe,
    [Parameter(Mandatory)][string]$UpgradeScript,
    [Parameter(Mandatory)][hashtable]$UpgradePins,
    [Parameter(Mandatory)][string]$RollbackScript,
    [Parameter(Mandatory)][hashtable]$RollbackPins
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if (-not $IsWindows -or $env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    $env:RUNNER_OS -ne 'Windows' -or $env:GITHUB_JOB -ne 'windows-native-ipc') {
    throw 'Requires the disposable native Windows CI job.'
}
# The disposable user is unrelated to any Riido account. Never put a password
# on the command line, in the environment, in a file or in test output.
function New-StandardProfile {
    $name = 'riido' + [Guid]::NewGuid().ToString('N').Substring(0,14)
    $password = [Security.SecureString]::new()
    $user = $null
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
        return [pscustomobject]@{ User=$user; Password=$password }
    } catch {
        $password.Dispose()
        if ($user) { Remove-LocalUser -SID $user.SID }
        throw
    }
}

function Remove-StandardProfile($Account) {
    $Account.Password.Dispose()
    Remove-LocalUser -SID $Account.User.SID
}

function Assert-TestPair([string]$Cli,[hashtable]$Pins) {
    $dir = Split-Path -Parent $Cli
    $root = [Environment]::GetFolderPath([Environment+SpecialFolder]::ProgramFiles)
    if ([IO.Path]::GetDirectoryName($dir) -ne $root -or [IO.Path]::GetFileName($dir) -notmatch '^Riido CLI Custody [0-9a-f]{32}$' -or
        $Cli -ne (Join-Path $dir 'riido.exe') -or -not (Test-Path -LiteralPath $Cli -PathType Leaf)) {
        throw 'Expected the isolated CI installation.'
    }

    $helper = Join-Path $dir 'riido-cli-auth-helper.exe'
    if ((Get-FileHash -LiteralPath $Cli -Algorithm SHA256).Hash -ne $Pins.CliSha256 -or
        (Get-FileHash -LiteralPath $helper -Algorithm SHA256).Hash -ne $Pins.HelperSha256) {
        throw 'Registered pair differs from the expected test build.'
    }
}

function Test-StandardPhase($Account,[string]$Cli,[string]$Phase,[hashtable]$Pins) {
    Assert-TestPair $Cli $Pins
    $dir = Split-Path -Parent $Cli
    $child = $null
    $check = Join-Path $dir 'standard-account-check.ps1'
    $test = Join-Path $dir 'standard-upgrade.test.exe'
    [IO.File]::Copy((Join-Path $PSScriptRoot 'standard-account-check.ps1'),$check,$false)
    try {
        [IO.File]::Copy($Probe,$test,$false)
        $start = [Diagnostics.ProcessStartInfo]::new()
        $start.FileName = Join-Path $PSHOME 'pwsh.exe'
        $start.UseShellExecute = $false
        $start.WorkingDirectory = $dir
        $start.UserName = $Account.User.Name
        $start.Domain = '.'
        $start.Password = $Account.Password
        $start.LoadUserProfile = $true
        $start.RedirectStandardOutput = $true
        $start.RedirectStandardError = $true
        foreach ($arg in '-NoLogo','-NoProfile','-NonInteractive','-File',$check,'-ExpectedSid',$Account.User.SID.Value,'-Arch',$Arch,'-Phase',$Phase) {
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
            if ($message -cmatch '^failed-(identity|profile|registration|command|version|status-[12]|upgrade-probe(?:-(?:user|image|origin|listen|slots|isolation|seed|outage|work|save|request|cleanup|(?:browser|desktop)-(?:response|offline|auth|unavailable)))?)$') {
                throw "$Phase $message"
            }
            throw "Standard account check failed with exit code $($child.ExitCode)."
        }
    } finally {
        if ($child) { $child.Dispose() }
        Remove-Item -LiteralPath $check,$test -Force
    }
    if ($Phase -eq 'upgrade') {
        Write-Host "Standard user on $Arch saved and reread one Korean title per identity with cached synthetic write access."
        Write-Host "Standard user on $Arch checked receipts and fresh reads after HTTP 503 before and after commit for both identities without replay."
        Write-Host "Standard user on $Arch read the synthetic task under both upgraded identities."
        Write-Host "Standard user on $Arch preserved both access records through HTTP 503, retried once and recovered both identities."
    }
    if ($Phase -eq 'isolated') {
        Write-Host "Second standard user on $Arch had empty slots and four authentication refusals with zero loopback requests."
        return
    }
    if ($Phase -ne "upgrade") { Write-Host "Standard user on $Arch rejected writes without workspace consent during $Phase." }
    Write-Host "Standard user on $Arch passed $Phase with browser and Desktop identities without interactive input."
}

. "$PSScriptRoot/WindowsEvidence.ps1"
function Assert-RetiredRegistration([byte[]]$Snapshot) {
    try { Confirm-RiidoRegistrationUnchanged $Snapshot } catch {
        if ($_.Exception.Message -cne 'CLI registration changed. Check again after the update finishes.') { throw }
        return
    }
    throw 'Accepted a retired registration during preflight.'
}

$original = $null
$candidate = $null
$restored = $null
$passed = $false
try {
    Assert-TestPair $Installed $RollbackPins
    $firstRecord = Get-RiidoMachineRegistration
    $original = New-StandardProfile
    Test-StandardPhase $original $Installed 'first' $RollbackPins
    Confirm-RiidoRegistrationUnchanged $firstRecord
    $candidate = & $UpgradeScript @UpgradePins
    Assert-RetiredRegistration $firstRecord
    $upgradeRecord = Get-RiidoMachineRegistration
    $second = New-StandardProfile
    try {
        if ($original.User.SID.Value -eq $second.User.SID.Value) { throw 'Expected two distinct accounts.' }
        Test-StandardPhase $second $candidate 'isolated' $UpgradePins
    } finally { Remove-StandardProfile $second }
    Test-StandardPhase $original $candidate 'upgrade' $UpgradePins
    Confirm-RiidoRegistrationUnchanged $upgradeRecord
    $restored = & $RollbackScript @RollbackPins
    Assert-RetiredRegistration $upgradeRecord
    # The restored pair has the original pins but a different registration path.
    Assert-RetiredRegistration $firstRecord
    $restoredRecord = Get-RiidoMachineRegistration
    Test-StandardPhase $original $restored 'rollback' $RollbackPins
    Confirm-RiidoRegistrationUnchanged $restoredRecord
    Write-Host "Registration checks on $Arch accepted three stable snapshots and rejected three stale snapshots across upgrade and rollback."
    $passed = $true
} finally {
    if ($original) { Remove-StandardProfile $original }
    if ($candidate -and $candidate -ne $Installed) { Remove-Item -LiteralPath (Split-Path -Parent $candidate) -Recurse -Force }
    if ($restored -and -not $passed) { Remove-Item -LiteralPath (Split-Path -Parent $restored) -Recurse -Force }
}
Write-Host "Standard Windows user on $Arch verified the registered CLI version and two local status reads. Both temporary users removed."
Write-Output $restored
