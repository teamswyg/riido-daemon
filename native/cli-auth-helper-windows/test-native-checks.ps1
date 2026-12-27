#Requires -Version 7.1
# No certificate, registry, credential or network access.
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/native-checks.ps1"

function Assert-Rejected([scriptblock]$Check) {
    try { & $Check } catch { return }
    throw 'An invalid native execution record was accepted.'
}

foreach ($arch in 'amd64','arm64') {
    $machine = if ($arch -eq 'amd64') { 'X64' } else { 'Arm64' }
    $other = if ($arch -eq 'amd64') { 'ARM64' } else { 'X64' }
    $config = @{ Arch=$arch; OS=$machine; Process=$machine; Runner=$machine.ToUpperInvariant()
                 GoHost=$arch; GoTarget=$arch; GoOS='windows' }
    Assert-NativeArchitecture @config
    foreach ($field in 'OS','Process','Runner','GoHost','GoTarget','GoOS') {
        $bad = $config.Clone()
        $bad[$field] = if ($field -eq 'GoOS') { 'darwin' }
                        elseif ($field -like 'Go*') { if ($arch -eq 'amd64') { 'arm64' } else { 'amd64' } }
                        else { $other }
        Assert-Rejected { Assert-NativeArchitecture @bad }
    }
}
Assert-TestPasses -Counts @{TestA=20} -Required TestA -Count 20
Assert-Rejected { Assert-TestPasses -Counts @{} -Required TestA -Count 1 }
Assert-Rejected { Assert-TestPasses -Counts @{TestA=19} -Required TestA -Count 20 }
Assert-Rejected { Assert-TestPasses -Counts @{TestA=1} -Required TestA,TestB -Count 1 }
Assert-Rejected { Assert-TestPasses -Counts @{TestAChild=1} -Required TestA -Count 1 }
