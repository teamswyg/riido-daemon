# Windows CLI user authentication

The standalone Windows x64 and ARM64 package includes `riido.exe`, the matching
`riido-cli-auth-helper.exe` and a PowerShell 7 registration script. User login
requires an interactive Windows account and Microsoft Software Key Storage
Provider strong private-key protection. CNG prompts for its high-protection
password when setting up and using the credential and installation keys.

The release operator signs both executables using the organization’s trusted
Authenticode identity and publishes their **post-signing** SHA-256 digests and
the signing certificate's SHA-256 fingerprint through a verified release channel.
From a verified archive, a Windows administrator runs the following once for
each new release in native 64-bit PowerShell 7.1 or later. Use the x64 package
on x64 Windows and the ARM64 package on ARM64 Windows. Both executables must
match the OS, including during rollback. A mismatch leaves the existing
registration in place. Replace the three fields with the independently obtained
values.

```powershell
.\windows-custody\Register-RiidoCliCustody.ps1 -PublisherCertificateSha256 <certificate> -CliSha256 <cli> -HelperSha256 <helper>
```

Repeat registration of the same healthy pair preserves its path. Registration
of a different release returns a new directory. Registration never edits PATH.
Overlapping installs of the same package reuse one verified path. If another
installer holds the registration lock for 15 seconds, let it finish and retry
with the same verified package. No sign-out or account recovery is needed.

### Select the registered CLI in a standard PowerShell terminal

From the verified package directory, run this in the terminal where you will
use Riido. Use it again in a new terminal or after an upgrade or rollback if
the old CLI is still first on PATH.

```powershell
.\windows-custody\Register-RiidoCliCustody.ps1 -UseRegisteredCli
```

This mode needs no elevation or fingerprint entry. It checks both installed
files against the administrator's versioned registration before prepending the
directory to this session's PATH. It leaves profiles and persistent environment
variables alone. If a shell alias or function hides the CLI, the command
restores PATH and stops. Use the verified absolute path returned by the
administrator instead. For legacy registrations keep using the existing path.
Check an existing login with `riido auth status --json` before considering a
new login. Changing PATH never resets the account or starts recovery.

### Optional Windows Terminal entry

To start a fresh shell with the current CLI selected, have the administrator
keep the verified registration script in a stable, administrator-controlled
directory. Update that copy from the verified package when the selector changes.
In Windows Terminal create a profile using a command line like the following.
Use the full paths to your native PowerShell 7 and the verified script.

```text
"C:\Program Files\PowerShell\7\pwsh.exe" -NoLogo -NoProfile -File "C:\Program Files\Riido Shell\Register-RiidoCliCustody.ps1" -UseRegisteredCli -OpenShell
```

Open this profile as a standard user. Each launch checks the registered CLI and
helper again, including after an update or rollback. If the check fails, no
child shell starts. Existing terminals keep their original environment.
The optional shell skips PowerShell profiles and exits with `exit`. Removing
the Terminal entry leaves the installation and login intact.

For a new login, run the returned absolute `riido.exe` path with `auth login --browser`. The CLI
and worker authenticate the running peer with the administrator’s installed
image pins, and each protected operation runs in a bounded helper. The helper
requires fresh CNG high-protection approval for credential unwrap or P-256
signing and rejects providers that allow silent use. The current user's local
registry holds encrypted credentials. Sign-out removes the credential record.
For removal, an administrator removes the registration at
`HKLM\SOFTWARE\Riido\CLI Custody\v1` and the registered program directory.
Only the matching registered release can serve credentials. The installer verifies both copies in a fresh directory before publishing their path and both digests in one registry update. An interrupted registration before publication leaves the previous release active. Existing registrations are recognized until the next successful update.

If registration stops during the registry write, the verified directory is
retained because Windows may already be using it. Retry registration with
the same verified package and pins. The installer reuses the selected pair
if publication succeeded. Do not delete folders or reset user logins to retry.

The public signing identity and a release signed with it must be supplied for
distribution. The unsigned CI archive cannot be registered. Acceptance requires
a physical interactive Windows account, native policy/denial/caching checks,
staging OAuth login, refresh and logout. NSIS/MSIX and unattended services need
separate integration.

### Preparing a signed tag

From a clean checkout of the intended release commit, prepare both x64 and ARM64
inputs in a directory outside the checkout. Set `$Version` to the intended tag
and `$Output` to a fresh directory. Set `$Revision` to the approved full Git commit. For each `$Arch` (`amd64` or `arm64`):

```powershell
$ErrorActionPreference = 'Stop'
if ((git rev-parse HEAD) -cne $Revision -or $LASTEXITCODE -ne 0) { throw 'Wrong release checkout.' }
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = $Arch
$cli = Join-Path $Output "riido_windows_${Arch}.exe"
$helper = Join-Path $Output "riido-cli-auth-helper_windows_${Arch}.exe"
go build -trimpath -buildvcs=true -ldflags "-s -w -X main.binaryVersion=$Version" -o $cli ./cmd/riido
if ($LASTEXITCODE -ne 0) { throw 'CLI build failed.' }
go build -trimpath -buildvcs=true -o $helper ./cmd/riido-windows-custody
if ($LASTEXITCODE -ne 0) { throw 'Helper build failed.' }
& ./native/cli-auth-helper-windows/Test-RiidoSigningInputs.ps1 -Arch $Arch -Revision $Revision -InputDirectory $Output
```

Stop before signing if either check fails. A linked worktree can produce files
without Git metadata even with `-buildvcs=true`. In that case build both images
from an independent clean clone at the approved commit. Keep the worktree intact.
The check reads both Go build records without executing the images. On matching
native Windows, verify that the locally built CLI prints `riido-daemon $Version`
for both `version` and `--version`. Record cross-build results separately.

Sign and timestamp both images using the organization's Authenticode process.
After signing, create the release record and Authenticode-sign and timestamp it
with the same publisher:

```powershell
$cliHash = (Get-FileHash $cli -Algorithm SHA256).Hash
$helperHash = (Get-FileHash $helper -Algorithm SHA256).Hash
if ((git rev-parse HEAD) -cne $Revision -or $LASTEXITCODE -ne 0) { throw 'Release checkout changed.' }
$record = Join-Path $Output "riido-release_windows_${Arch}.psd1"
"@{Version='$Version'; Revision='$Revision'; Arch='$Arch'; CliSha256='$cliHash'; HelperSha256='$helperHash'}" |
    Set-Content -LiteralPath $record -Encoding utf8BOM
```

Upload the two signed executables and signed record per architecture to a draft
GitHub Release targeting that commit. Set repository variable
`RIIDO_WINDOWS_PUBLISHER_SHA256` to the independently verified public signing
certificate SHA-256 fingerprint before pushing the tag. The tag job verifies
both signatures, the signed record, source revision, architecture and digests
before writing the final ZIP. The two image digests can be read from the
verified `WINDOWS_RELEASE.psd1` inside the published package.
