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
each new release in 64-bit PowerShell 7.1 or later. Replace the three fields with
the independently obtained values.

```powershell
.\windows-custody\Register-RiidoCliCustody.ps1 -PublisherCertificateSha256 <certificate> -CliSha256 <cli> -HelperSha256 <helper>
```

Run the returned absolute `riido.exe` path with `auth login --browser`. The CLI
and worker authenticate the running peer with the administrator’s installed
image pins, and each protected operation runs in a bounded helper. The helper
requires fresh CNG high-protection approval for credential unwrap or P-256
signing and rejects providers that allow silent use. The current user's local
registry holds encrypted credentials. Sign-out removes the credential record.
For removal, an administrator removes the registration at
`HKLM\SOFTWARE\Riido\CLI Custody\v1` and the registered program directory.
Only the matching registered release can serve credentials. The installer verifies both copies in a fresh directory before publishing their path and both digests in one registry update. An interrupted registration before publication leaves the previous release active. Existing registrations are recognized until the next successful update.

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
