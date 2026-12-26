#Requires -Version 7.1
# Run by test-standard-account.ps1 under the temporary user's profile only.
param(
    [Parameter(Mandatory)][string]$ExpectedSid,
    [Parameter(Mandatory)][ValidateSet('amd64','arm64')][string]$Arch,
    [Parameter(Mandatory)][ValidateSet('first','isolated','upgrade','rollback')][string]$Phase
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$stage = 'identity'
try {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    try {
        $principal = [Security.Principal.WindowsPrincipal]::new($identity)
        if ($identity.User.Value -ne $ExpectedSid -or $identity.IsSystem -or
            $identity.Groups.Value -contains 'S-1-5-32-544' -or
            $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator) -or
            -not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::User)) {
            throw 'Expected a standard user'
        }
    } finally { $identity.Dispose() }
    $stage = 'profile'
    $profileRoot = [Environment]::GetFolderPath([Environment+SpecialFolder]::UserProfile)
    if (-not $profileRoot -or $profileRoot -ne $env:USERPROFILE -or
        -not (Test-Path -LiteralPath "Registry::HKEY_USERS\$ExpectedSid")) { throw 'Profile not loaded' }
    $machine = if ($Arch -eq 'amd64') { 'X64' } else { 'Arm64' }
    if ([Runtime.InteropServices.RuntimeInformation]::ProcessArchitecture.ToString() -ne $machine) {
        throw 'Wrong process architecture'
    }
    $stage = 'registration'
    $record = [Microsoft.Win32.Registry]::GetValue('HKEY_LOCAL_MACHINE\SOFTWARE\Riido\CLI Custody\v1','Directory',$null)
    if ($record -isnot [byte[]] -or $record.Length -le 66 -or $record[0] -ne 0 -or $record[1] -ne 1 -or
        [Text.Encoding]::UTF8.GetString($record,66,$record.Length-66) -ne $PSScriptRoot) { throw 'Wrong registration' }
    $stage = 'command'
    # This PATH is local to the test process. Do not change user or machine PATH.
    $env:PATH = "$PSScriptRoot;$env:PATH"
    $env:RIIDO_CLI_API_URL = 'http://127.0.0.1:36472'
    $command = Get-Command riido -ErrorAction Stop
    if ($command.CommandType -ne 'Application' -or $command.Source -ne (Join-Path $PSScriptRoot 'riido.exe')) {
        throw 'Wrong CLI selected'
    }
    $stage = 'version'
    $expectedVersion = if ($Phase -in 'isolated','upgrade') { 'riido-daemon v0.0.1-ci' } else { 'riido-daemon v0.0.0-ci' }
    $version = & riido --version
    if ($LASTEXITCODE -ne 0 -or "$version".Trim() -cne $expectedVersion) { throw 'Unexpected version' }
    foreach ($attempt in 1,2) {
        $stage = "status-$attempt"
        $result = & riido auth status --json | ConvertFrom-Json
        if ($LASTEXITCODE -ne 0 -or $result.data.user_credential -ne 'absent' -or
            $result.data.api_verification -ne 'not_checked') { throw 'Expected empty local status' }
    }
    $stage = 'upgrade-probe'
    $env:RIIDO_TEST_STANDARD_SID = $ExpectedSid
    $env:RIIDO_TEST_UPGRADE_PHASE = $Phase
    $result = & "$PSScriptRoot/standard-upgrade.test.exe" '-test.run' '^TestStandardWindowsUpgrade$' '-test.v' '-test.timeout' 65s
    if ($LASTEXITCODE -ne 0 -or -not ($result -cmatch '^--- PASS: TestStandardWindowsUpgrade ')) {
        foreach ($line in $result) {
            if ($line -cmatch 'upgrade-failure ([a-z-]{1,24})$') {
                $stage = "upgrade-probe-$($Matches[1])"
                break
            }
        }
        throw 'Standard-user upgrade probe failed'
    }
    Write-Output 'standard-user-ok'
} catch {
    Write-Output "failed-$stage"
    exit 1
}
