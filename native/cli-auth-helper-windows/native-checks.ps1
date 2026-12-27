#Requires -Version 7.1
function Assert-NativeArchitecture {
    param([ValidateSet('amd64','arm64')][string]$Arch, [string]$OS, [string]$Process,
          [string]$Runner, [string]$GoHost, [string]$GoTarget, [string]$GoOS)
    $machine = if ($Arch -ceq 'amd64') { 'X64' } else { 'ARM64' }
    if ($OS -ne $machine -or $Process -ne $machine -or $Runner -ne $machine -or
        $GoHost -cne $Arch -or $GoTarget -cne $Arch -or $GoOS -cne 'windows') {
        throw "Expected native $Arch, got runner=$Runner OS=$OS PowerShell=$Process Go=$GoHost target=$GoOS/$GoTarget"
    }
}

function Assert-NativeWindows([string]$Arch) {
    $go = go env -json GOHOSTARCH GOARCH GOOS | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0) { throw 'Cannot identify the Go toolchain.' }
    $osArch = [Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
    $processArch = [Runtime.InteropServices.RuntimeInformation]::ProcessArchitecture.ToString()
    Assert-NativeArchitecture $Arch $osArch $processArch $env:RUNNER_ARCH $go.GOHOSTARCH $go.GOARCH $go.GOOS
    Write-Host "Native Windows runner=$env:RUNNER_ARCH OS=$osArch PowerShell=$processArch Go=$($go.GOHOSTARCH) target=$Arch"
}

function Assert-TestPasses([hashtable]$Counts, [string[]]$Required, [int]$Count) {
    foreach ($name in $Required) {
        if ($Counts[$name] -ne $Count) { throw "Expected $Count passes for $name, got $([int]$Counts[$name])." }
    }
}

# A successful go test exit also covers empty selections and skipped tests.
function Invoke-NativeGoTest {
    param([string]$Package, [string]$Pattern, [string[]]$Required, [int]$Count = 1, [string]$Timeout = '3m')
    $passed = @{}
    go test -json $Package -run $Pattern "-count=$Count" "-timeout=$Timeout" | ForEach-Object {
        $event = $_ | ConvertFrom-Json
        if ($event.Output) { Write-Host -NoNewline $event.Output }
        if ($event.Action -eq 'pass' -and $event.Test) { $passed[$event.Test]++ }
    }
    if ($LASTEXITCODE -ne 0) { throw "Go tests failed for $Package ($Pattern)." }
    Assert-TestPasses $passed $Required $Count
}
