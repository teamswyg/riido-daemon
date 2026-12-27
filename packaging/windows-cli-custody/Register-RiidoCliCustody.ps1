#Requires -Version 7.1
[CmdletBinding(DefaultParameterSetName='Register')]
param(
    [Parameter(Mandatory,ParameterSetName='Register')][ValidatePattern('^[a-fA-F0-9]{64}$')][string]$PublisherCertificateSha256,
    [Parameter(Mandatory,ParameterSetName='Register')][ValidatePattern('^[a-fA-F0-9]{64}$')][string]$CliSha256,
    [Parameter(Mandatory,ParameterSetName='Register')][ValidatePattern('^[a-fA-F0-9]{64}$')][string]$HelperSha256,
    [Parameter(Mandatory,ParameterSetName='Session')][switch]$UseRegisteredCli,
    [Parameter(ParameterSetName='Session')][switch]$OpenShell
)
$ErrorActionPreference = 'Stop'
if (-not $IsWindows) { throw 'Windows PowerShell 7.1 or later is required.' }
if ($PSCmdlet.ParameterSetName -eq 'Register') {
    # Check the effective token before any registration or filesystem writes.
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    try {
        $principal = [Security.Principal.WindowsPrincipal]::new($identity)
        if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
            throw 'Registration requires an elevated Windows administrator.'
        }
    } finally { $identity.Dispose() }
}
if (-not [Environment]::Is64BitProcess) { throw 'Use native 64-bit PowerShell.' }
function Assert-RegistrationImage {
    param([string]$Path, [string]$Target)
    $expected = switch ($Target) {
        'X64'   { [System.Reflection.PortableExecutable.Machine]::Amd64 }
        'Arm64' { [System.Reflection.PortableExecutable.Machine]::Arm64 }
        default { throw 'Registration requires x64 or ARM64 Windows.' }
    }
    $stream = [IO.File]::OpenRead($Path)
    try {
        $reader = [System.Reflection.PortableExecutable.PEReader]::new($stream)
        try {
            $headers = $reader.PEHeaders
            if (-not $headers.IsExe -or $headers.IsDll -or $headers.PEHeader.Magic -ne 'PE32Plus' -or
                $headers.CoffHeader.Machine -ne $expected) {
                throw "Expected a native Windows executable for $Target. Check the CLI and helper package."
            }
        } finally { $reader.Dispose() }
    } finally { $stream.Dispose() }
}

# Reuse only an intact pair that was already published by this installer.
# A malformed or older record is not a shortcut around normal registration.
function Find-MatchingInstallation {
    param($Record, [string]$Root, [hashtable]$Pins)
    if ($Record -isnot [byte[]] -or $Record.Length -le 66 -or $Record[0] -ne 0 -or $Record[1] -ne 1) { return }
    if ([Convert]::ToHexString($Record,2,32) -ne $Pins['riido.exe'] -or
        [Convert]::ToHexString($Record,34,32) -ne $Pins['riido-cli-auth-helper.exe']) { return }
    try {
        $dir = [Text.UTF8Encoding]::new($false,$true).GetString($Record,66,$Record.Length-66)
        if ([IO.Path]::GetDirectoryName($dir) -ne $Root -or
            [IO.Path]::GetFileName($dir) -cnotmatch '^Riido CLI Custody [0-9a-f]{32}\z') { return }
        $folderInfo = Get-Item -LiteralPath $dir -ErrorAction Stop
        if (-not $folderInfo.PSIsContainer -or ($folderInfo.Attributes -band [IO.FileAttributes]::ReparsePoint)) { return }
        foreach ($name in $Pins.Keys) {
            $file = Join-Path $dir $name
            $item = Get-Item -LiteralPath $file -ErrorAction Stop
            if ($item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { return }
            if ((Get-FileHash -LiteralPath $file -Algorithm SHA256 -ErrorAction Stop).Hash -ne $Pins[$name]) { return }
        }
        return (Join-Path $dir 'riido.exe')
    } catch { return }
}

function Get-SessionCliPath {
    param([string]$Cli)
    $folder = [IO.Path]::GetDirectoryName($Cli)
    if ($folder.Contains(';')) { throw 'Registered path cannot be added to PATH.' }
    if (-not $env:Path) { return $folder }
    if (($env:Path -split ';',2)[0] -eq $folder) { return $env:Path }
    return "$folder;$env:Path"
}

function Start-RegisteredCliShell {
    param([string]$Cli)
    # Use the current host by absolute path. No command text, profile edits,
    # execution-policy changes or installer arguments enter the new process.
    $start = [Diagnostics.ProcessStartInfo]::new()
    $start.FileName = Join-Path $PSHOME 'pwsh.exe'
    $start.UseShellExecute = $false
    $start.ArgumentList.Add('-NoLogo')
    $start.ArgumentList.Add('-NoProfile')
    $start.Environment['Path'] = Get-SessionCliPath $Cli
    $start.WorkingDirectory = (Get-Location -PSProvider FileSystem).ProviderPath
    $shell = [Diagnostics.Process]::Start($start)
    try {
        $shell.WaitForExit()
        if ($shell.ExitCode -ne 0) { throw "Registered CLI shell exited with code $($shell.ExitCode)." }
    } finally { $shell.Dispose() }
}

function Set-SessionCliPath {
    param([string]$Cli)
    $before = $env:Path
    try {
        $env:Path = Get-SessionCliPath $Cli
        $resolved = Get-Command -Name riido -ErrorAction Stop
        if ($resolved.CommandType -ne 'Application' -or $resolved.Source -ne $Cli) {
            throw 'Another command hides the registered CLI. Use the verified absolute path.'
        }
    } catch {
        $env:Path = $before
        throw
    }
}

$programs = [Environment]::GetFolderPath([Environment+SpecialFolder]::ProgramFiles)
if ($PSCmdlet.ParameterSetName -eq 'Session') {
    if (-not $UseRegisteredCli) { throw 'Specify -UseRegisteredCli to select the installed CLI.' }
    $key = [Microsoft.Win32.Registry]::LocalMachine.OpenSubKey('SOFTWARE\Riido\CLI Custody\v1', $false)
    if ($null -eq $key) { throw 'No Windows CLI registration.' }
    try {
        $record = $key.GetValue('Directory', $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
        if ($record -isnot [byte[]] -or $record.Length -le 66 -or $record[0] -ne 0 -or $record[1] -ne 1) {
            throw 'A current versioned CLI registration is required. Keep using the existing path for a legacy installation.'
        }
        $pins = @{
            'riido.exe' = [Convert]::ToHexString($record,2,32)
            'riido-cli-auth-helper.exe' = [Convert]::ToHexString($record,34,32)
        }
        $cli = Find-MatchingInstallation $record $programs $pins
        if (-not $cli) { throw 'The registered CLI and helper could not be verified.' }
        $current = $key.GetValue('Directory')
        if ($current -isnot [byte[]] -or [Convert]::ToBase64String($current) -cne [Convert]::ToBase64String($record)) {
            throw 'CLI registration changed. Retry after the update finishes.'
        }
    } finally { $key.Dispose() }
    if ($OpenShell) {
        Start-RegisteredCliShell $cli
        return
    }
    Set-SessionCliPath $cli
    return $cli
}
if ($PSCmdlet.ParameterSetName -ne 'Register') { throw 'Unknown registration mode.' }

$target = [Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
if ([Runtime.InteropServices.RuntimeInformation]::ProcessArchitecture.ToString() -ne $target) {
    throw "Use native $target PowerShell to register the CLI."
}
$source = Split-Path -Parent $PSScriptRoot
# A fresh directory under Program Files inherits the administrator-owned ACL.
# Validate both copied images there before replacing the active registration.
$folder = Join-Path $programs ('Riido CLI Custody ' + [Guid]::NewGuid().ToString('N'))
New-Item -Type Directory -Path $folder -ErrorAction Stop | Out-Null
$publicationStarted = $false
try {
    $names = @{'riido.exe' = $CliSha256; 'riido-cli-auth-helper.exe' = $HelperSha256}
    foreach ($name in $names.Keys) {
        $destination = Join-Path $folder $name
        Copy-Item -LiteralPath (Join-Path $source $name) -Destination $destination
        $signature = Get-AuthenticodeSignature -LiteralPath $destination
        if ($signature.Status -ne 'Valid' -or $null -eq $signature.SignerCertificate) { throw "Invalid Authenticode signature for $name." }
        $cert = $signature.SignerCertificate.GetCertHashString([Security.Cryptography.HashAlgorithmName]::SHA256)
        $hash = (Get-FileHash -LiteralPath $destination -Algorithm SHA256).Hash
        if ($cert -ne $PublisherCertificateSha256 -or $hash -ne $names[$name]) { throw "Release identity mismatch for $name." }
        Assert-RegistrationImage $destination $target
    }
    # REG_BINARY layout: NUL, format v1, CLI SHA-256, helper SHA-256, UTF-8 directory.
    # The previous installer stored the raw directory in this same value, so a
    # legacy reader also stops trusting its old image as soon as we publish.
    $record = [byte[]](@(0,1) + [Convert]::FromHexString($CliSha256) +
                       [Convert]::FromHexString($HelperSha256) + [Text.Encoding]::UTF8.GetBytes($folder))
    $gate = $null
    $held = $false
    $key = [Microsoft.Win32.Registry]::LocalMachine.CreateSubKey('SOFTWARE\Riido\CLI Custody\v1')
    try {
        # Serialize only the final read/verify/publish across logon sessions.
        # The mutex coordinates installers, never establishes trust in a pair.
        $gate = [Threading.Mutex]::new($false, 'Global\Riido.CliCustody.Register.v1')
        try {
            $held = $gate.WaitOne(15000)
        } catch [Threading.AbandonedMutexException] {
            # Ownership transferred. Re-read the record even after an interruption.
            $held = $true
        }
        if (-not $held) { throw 'Another CLI registration is in progress. Retry when it finishes.' }
        # Both incoming signatures and hashes have passed. Do not retire an
        # identical installation that existing shells and active work rely on.
        $current = $key.GetValue('Directory', $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
        $existing = Find-MatchingInstallation $current $programs $names
        if ($existing) {
            return $existing
        }
        # The registry may already point at this directory if publication
        # is interrupted before control returns. Never clean it up on doubt.
        $publicationStarted = $true
        $key.SetValue('Directory',$record,[Microsoft.Win32.RegistryValueKind]::Binary)
        $key.Flush()
    } finally {
        try {
            if ($held) { $gate.ReleaseMutex() }
        } finally {
            if ($gate) { $gate.Dispose() }
            $key.Dispose()
        }
    }
} finally {
    if (-not $publicationStarted) { Remove-Item -LiteralPath $folder -Recurse -Force }
}
Write-Output (Join-Path $folder 'riido.exe')
