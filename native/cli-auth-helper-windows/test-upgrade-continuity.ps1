# Keep one disposable loopback server and the original DPAPI slots across stages.
function Start-UpgradeContinuity([string]$Directory) {
    if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
        throw 'Requires a disposable hosted Windows job.'
    }
    $exe = Join-Path $Directory 'upgrade.test.exe'
    go test -c -o $exe ./internal/securecredential
    if ($LASTEXITCODE -ne 0) { throw 'Upgrade fixture build failed.' }
    $info = [Diagnostics.ProcessStartInfo]::new($exe)
    $info.UseShellExecute = $false
    $info.RedirectStandardInput = $true
    $info.RedirectStandardOutput = $true
    $info.StandardInputEncoding = [Text.UTF8Encoding]::new($false)
    $info.ArgumentList.Add('-test.run=^TestRegisteredWindowsUpgradeContinuity$')
    $info.ArgumentList.Add('-test.timeout=5m')
    $info.Environment['RIIDO_TEST_REGISTERED_UPGRADE'] = '1'
    return [Diagnostics.Process]::Start($info)
}

function Assert-UpgradeContinuity([Diagnostics.Process]$Probe, [string]$Stage) {
    $Probe.StandardInput.WriteLine($Stage)
    $Probe.StandardInput.Flush()
    $reply = $Probe.StandardOutput.ReadLineAsync()
    if (-not $reply.Wait(50000) -or $reply.Result -cne "verified-$Stage") {
        throw "Upgrade continuity failed at $Stage."
    }
    Write-Host "Upgrade continuity passed at $Stage for browser and Desktop."
}

function Stop-UpgradeContinuity([Diagnostics.Process]$Probe) {
    try {
        $Probe.StandardInput.Close()
        if (-not $Probe.WaitForExit(10000)) {
            $Probe.Kill($true)
            $Probe.WaitForExit()
            throw 'Upgrade continuity timed out.'
        }
        if ($Probe.ExitCode -ne 0) { throw 'Upgrade continuity did not finish cleanly.' }
    } finally {
        $Probe.Dispose()
    }
}
