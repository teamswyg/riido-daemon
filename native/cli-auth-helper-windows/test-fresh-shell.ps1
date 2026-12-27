#Requires -Version 7.1
# The caller supplies a stale PATH. Start a new, independent PowerShell through
# the verified package script, without inheriting a previously selected CLI.
param([string]$RegistrationScript, [string]$Current, [switch]$ExpectFailure)
$ErrorActionPreference = 'Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or -not $IsWindows) { throw 'Requires disposable Windows runner.' }
$start = [Diagnostics.ProcessStartInfo]::new()
$start.FileName = Join-Path $PSHOME 'pwsh.exe'
$start.UseShellExecute = $false
$start.RedirectStandardInput = $true
$start.RedirectStandardOutput = $true
$start.RedirectStandardError = $true
$start.Environment['RIIDO_EXPECTED_CLI'] = $Current
foreach ($arg in '-NoLogo','-NoProfile','-File',$RegistrationScript,'-UseRegisteredCli','-OpenShell') {
    $start.ArgumentList.Add($arg)
}
$child = [Diagnostics.Process]::Start($start)
try {
    $output = $child.StandardOutput.ReadToEndAsync()
    $errors = $child.StandardError.ReadToEndAsync()
    # No CLI runs before resolution succeeds. Split the markers to distinguish
    # actual output from interactive input echoed by the console.
    $child.StandardInput.WriteLine('Write-Output ("shell-" + "started")')
    $child.StandardInput.WriteLine('if ((Get-Command riido).Source -ne $env:RIIDO_EXPECTED_CLI) { exit 10 }')
    $child.StandardInput.WriteLine('$s = & riido auth status --json | ConvertFrom-Json')
    $child.StandardInput.WriteLine('if ($LASTEXITCODE -ne 0 -or $s.data.user_credential -ne "absent" -or $s.data.api_verification -ne "not_checked") { exit 11 }')
    $child.StandardInput.WriteLine('Write-Output ("shell-" + "verified")')
    $child.StandardInput.WriteLine('exit 0')
    $child.StandardInput.Close()
    if (-not $child.WaitForExit(30000)) {
        $child.Kill($true)
        throw 'Fresh terminal did not exit.'
    }
    $text = $output.GetAwaiter().GetResult()
    $detail = $errors.GetAwaiter().GetResult()
    if ($ExpectFailure) {
        if ($child.ExitCode -eq 0 -or $text.Contains('shell-started') -or $detail -notlike '*current versioned CLI registration*') {
            throw 'Invalid registration did not prevent shell startup.'
        }
    } elseif ($child.ExitCode -ne 0 -or -not $text.Contains('shell-verified')) {
        throw "Fresh terminal failed its CLI check (exit $($child.ExitCode))."
    }
} finally { $child.Dispose() }
