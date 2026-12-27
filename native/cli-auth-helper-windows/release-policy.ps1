function Assert-ReleaseTimestamp($Signature, [string]$Version) {
    if ($null -ne $Signature.TimeStamperCertificate) { return }
    # Only the disposable registration test uses an offline self-signed publisher.
    # A tag build must never accept that exception, including a tag named v0.0.0-ci.
    $cert = $Signature.SignerCertificate
    if ($Version -ceq 'v0.0.0-ci' -and $env:GITHUB_ACTIONS -ceq 'true' -and
        $env:RUNNER_ENVIRONMENT -ceq 'github-hosted' -and $env:RUNNER_OS -ceq 'Windows' -and
        ($env:GITHUB_REF -cmatch '^refs/pull/[0-9]+/merge$' -or $env:GITHUB_REF -ceq 'refs/heads/main') -and
        $cert.Subject -cmatch '^CN=Riido isolated CI [a-f0-9-]{36}$' -and
        $cert.Subject -ceq $cert.Issuer -and ($cert.NotAfter - $cert.NotBefore).TotalHours -le 4) { return }
    throw 'Missing Authenticode timestamp on Windows release input.'
}

function Copy-RegistrationFiles([string]$Destination, [string]$Revision) {
    New-Item -ItemType Directory -Path $Destination | Out-Null
    foreach ($name in @('README.md', 'Register-RiidoCliCustody.ps1')) {
        $path = "packaging/windows-cli-custody/$name"
        $copy = Join-Path $Destination $name
        Copy-Item -LiteralPath $path -Destination $copy
        Assert-RegistrationCopy $copy $path $Revision
    }
}

function Assert-RegistrationCopy([string]$copy, [string]$path, [string]$Revision) {
    $expected = git rev-parse --verify "${Revision}:$path"
    if ($LASTEXITCODE -ne 0 -or -not $expected) { throw "Missing release file $path." }
    # Use checkout filters for Windows CRLF normalization on the staged copy.
    $actual = git hash-object "--path=$path" -- $copy
    if ($LASTEXITCODE -ne 0 -or $actual -cne $expected) { throw "Wrong release file $path." }
}

function Assert-ReleaseRecord {
    param([hashtable]$Record, [string]$Arch, [string]$Version, [string]$Revision)
    # Check the original data file values before any string coercion.
    $expected = @{ Arch=$Arch; Version=$Version; Revision=$Revision }
    foreach ($field in 'Arch','Version','Revision','CliSha256','HelperSha256') {
        $value = $Record[$field]
        if ($value -isnot [string]) { throw "Invalid Windows release field $field." }
        if ($expected.ContainsKey($field)) {
            if ($value -cne $expected[$field]) { throw "Invalid Windows release field $field." }
        } elseif ($value -notmatch '^[0-9a-f]{64}\z') {
            throw "Invalid Windows release field $field."
        }
    }
}

function Assert-WindowsBuildSettings {
    param([hashtable]$Settings, [string]$Arch, [string]$Revision)
    $expected = [ordered]@{GOOS='windows'; GOARCH=$Arch; vcs='git'; 'vcs.revision'=$Revision; 'vcs.modified'='false'}
    foreach ($key in $expected.Keys) {
        if ($Settings[$key] -isnot [string] -or $Settings[$key] -cne $expected[$key]) {
            throw "Unexpected or missing Windows build setting $key."
        }
    }
}

function Assert-WindowsBuild {
    param([string]$Path, [ValidateSet('riido','riido-cli-auth-helper')][string]$Name,
          [string]$Arch, [string]$Revision)
    $file = Get-Item -LiteralPath $Path -ErrorAction Stop
    if ($file.PSIsContainer -or ($file.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
        throw "Expected a regular Windows build for $Name."
    }
    $package = if ($Name -ceq 'riido') { 'riido' } else { 'riido-windows-custody' }
    $info = go version -m -json $file.FullName | ConvertFrom-Json -ErrorAction Stop
    if ($LASTEXITCODE -ne 0 -or $info.Path -cne "github.com/teamswyg/riido-daemon/cmd/$package") {
        throw "Wrong Go image for $Name."
    }
    $settings = @{}
    foreach ($item in $info.Settings) { $settings.Add($item.Key,$item.Value) }
    Assert-WindowsBuildSettings $settings $Arch $Revision
}
