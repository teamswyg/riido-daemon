#Requires -Version 7.1
function Get-RiidoMachineRegistration {
    $key = [Microsoft.Win32.Registry]::LocalMachine.OpenSubKey('SOFTWARE\Riido\CLI Custody\v1',$false)
    if ($null -eq $key) { throw 'No machine registration' }
    try {
        $raw = $key.GetValue('Directory',$null,[Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
        if ($raw -isnot [byte[]] -or $key.GetValueKind('Directory') -ne [Microsoft.Win32.RegistryValueKind]::Binary) {
            throw 'Unexpected registration type'
        }
        return ,$raw
    } finally { $key.Dispose() }
}

function Confirm-RiidoRegistrationUnchanged([byte[]]$Snapshot) {
    $current = Get-RiidoMachineRegistration
    if ($current -isnot [byte[]] -or [Convert]::ToHexString($current) -cne [Convert]::ToHexString($Snapshot)) {
        throw 'CLI registration changed. Check again after the update finishes.'
    }
}

function Read-RiidoRecord([byte[]]$Bytes) {
    if ($Bytes.Length -le 66 -or $Bytes[0] -ne 0 -or $Bytes[1] -ne 1) {
        throw 'Registration absent, incomplete or legacy. Preserve it for the upgrade test.'
    }
    $dir = [Text.UTF8Encoding]::new($false,$true).GetString($Bytes,66,$Bytes.Length-66)
    if ($dir.Contains([char]0) -or [string]::IsNullOrWhiteSpace($dir)) { throw 'Invalid path' }
    return @{
        CliSha256 = [Convert]::ToHexString($Bytes,2,32)
        HelperSha256 = [Convert]::ToHexString($Bytes,34,32)
        Directory = $dir
    }
}
function Confirm-RiidoRecord($Record,$Release,[string]$Arch,[string]$Version,[string]$Revision) {
    foreach ($field in 'Arch','Version','Revision','CliSha256','HelperSha256') {
        if ($Release[$field] -isnot [string]) { throw 'Invalid release metadata' }
    }
    if ($Release.Arch -cne $Arch -or $Release.Revision -cne $Revision -or $Release.Version -cne $Version) {
        throw 'Different build'
    }
    foreach ($field in 'CliSha256','HelperSha256') {
        if ($Release[$field] -notmatch '^[0-9a-f]{64}$' -or $Record[$field] -ne $Release[$field]) {
            throw 'Installation does not match signed pair'
        }
    }
}

function Confirm-NativeImage([string]$Path, [string]$Arch) {
    $reader = [IO.BinaryReader]::new([IO.File]::OpenRead($Path))
    try {
        if ($reader.ReadUInt16() -ne 0x5a4d) { throw 'Missing MZ header' }
        $reader.BaseStream.Position = 0x3c
        $reader.BaseStream.Position = $reader.ReadUInt32()
        if ($reader.ReadUInt32() -ne 0x4550) { throw 'Missing PE header' }
        $expected = switch -CaseSensitive ($Arch) {
            'amd64' { 0x8664 }
            'arm64' { 0xaa64 }
            default { throw 'Unsupported architecture' }
        }
        if ($reader.ReadUInt16() -ne $expected) { throw 'Different native image architecture' }
    } finally { $reader.Dispose() }
}
