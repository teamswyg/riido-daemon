$ErrorActionPreference='Stop'
Set-StrictMode -Version Latest
foreach ($file in 'Test-RiidoStandardUser.ps1','WindowsEvidence.ps1','test-standard-account.ps1','standard-account-check.ps1') {
    $tokens=$null
    $errors=$null
    $ast=[Management.Automation.Language.Parser]::ParseFile((Join-Path $PSScriptRoot $file),[ref]$tokens,[ref]$errors)
    if ($errors.Count) { throw $errors[0] }
    # An unquoted -test.run can become two arguments, -test and .run.
    if ($ast.Find({param($node)
        $node -is [Management.Automation.Language.CommandParameterAst] -and $node.ParameterName -eq 'test'
    },$true)) { throw 'Quote dotted Go test flags for native commands.' }
}
$probe = Get-Command "$PSScriptRoot/standard-account-check.ps1"
if (-not $probe.Parameters.ContainsKey('Phase')) { throw 'Missing standard-user upgrade phase' }
$phases = $probe.Parameters.Phase.Attributes | Where-Object { $_ -is [Management.Automation.ValidateSetAttribute] }
if (($phases.ValidValues -join ',') -cne 'first,isolated,upgrade,rollback') { throw 'Missing second-profile check after replacement.' }
. "$PSScriptRoot/WindowsEvidence.ps1"
function Expect-Rejected([scriptblock]$Action) {
    try { $null=& $Action } catch { return }
    throw 'Accepted unexpected input'
}
# The CI fixture must reject this synthetic invocation before creating an account.
Expect-Rejected { & "$PSScriptRoot/test-standard-account.ps1" -Installed 'missing.exe' -Arch 'amd64' -Probe 'missing' -UpgradeScript 'missing' -RollbackScript 'missing' -UpgradePins @{} -RollbackPins @{} }
$dir="C:\Program Files\Riido CLI Custody " + ('a'*32)
$cli='AB'*32
$helper='CD'*32
$rev='b'*40
$bytes=[byte[]](@(0,1)+[Convert]::FromHexString($cli)+[Convert]::FromHexString($helper)+[Text.Encoding]::UTF8.GetBytes($dir))
$parsed=Read-RiidoRecord $bytes
if ($parsed.Directory -cne $dir -or $parsed.CliSha256 -cne $cli -or $parsed.HelperSha256 -cne $helper) { throw 'Decode failed' }
Expect-Rejected { Read-RiidoRecord $bytes[0..65] }
Expect-Rejected { Read-RiidoRecord ([Text.Encoding]::UTF8.GetBytes($dir)) }
Expect-Rejected { Read-RiidoRecord ($bytes + @(0)) }
Expect-Rejected { Read-RiidoRecord ($bytes + @(255)) }
# Hold the same verified image hashes while changing only the selected directory.
& {
    $current = $bytes.Clone()
    function Get-RiidoMachineRegistration { return ,$current }
    Confirm-RiidoRegistrationUnchanged $bytes
    foreach ($index in 2,34,66) {
        $current = $bytes.Clone()
        $current[$index] = $current[$index] -bxor 1
        Expect-Rejected { Confirm-RiidoRegistrationUnchanged $bytes }
    }
    $current = $null
    Expect-Rejected { Confirm-RiidoRegistrationUnchanged $bytes }
}
foreach ($arch in 'amd64','arm64') {
    $release=@{Arch=$arch;Version='v0.0.0-ci';Revision=$rev;CliSha256=$cli;HelperSha256=$helper}
    Confirm-RiidoRecord $parsed $release $arch 'v0.0.0-ci' $rev
    foreach ($field in $release.Keys) {
        $changed=$release.Clone()
        $changed[$field]=@($release[$field])
        Expect-Rejected { Confirm-RiidoRecord $parsed $changed $arch 'v0.0.0-ci' $rev }
        $changed=$release.Clone()
        $changed[$field]='0'*64
        Expect-Rejected { Confirm-RiidoRecord $parsed $changed $arch 'v0.0.0-ci' $rev }
    }
}
if (-not $IsWindows) {
    try { & "$PSScriptRoot/Test-RiidoStandardUser.ps1" -Arch arm64 -Version v0.0.0-ci -Revision $rev -PublisherCertificateSha256 $cli -Manifest 'WINDOWS_RELEASE.psd1'; throw 'Accepted wrong platform' }
    catch { if ($_.Exception.Message -notlike 'Requires a Windows user session*') { throw } }
}
$sample = New-TemporaryFile
try {
    foreach ($arch in 'amd64','arm64') {
        $image = [byte[]]::new(72)
        $image[0] = 0x4d
        $image[1] = 0x5a
        $image[0x3c] = 64
        $image[64] = 0x50
        $image[65] = 0x45
        $machine = if ($arch -eq 'amd64') { 0x8664 } else { 0xaa64 }
        [BitConverter]::GetBytes([uint16]$machine).CopyTo($image,68)
        [IO.File]::WriteAllBytes($sample.FullName,$image)
        Confirm-NativeImage $sample.FullName $arch
        $other = if ($arch -eq 'amd64') { 'arm64' } else { 'amd64' }
        Expect-Rejected { Confirm-NativeImage $sample.FullName $other }
        [IO.File]::WriteAllBytes($sample.FullName,$image[0..66])
        Expect-Rejected { Confirm-NativeImage $sample.FullName $arch }
    }
} finally { Remove-Item -LiteralPath $sample.FullName }
"PowerShell parser and synthetic registration checks passed ($($PSVersionTable.OS)). No installation or Windows user verification."
