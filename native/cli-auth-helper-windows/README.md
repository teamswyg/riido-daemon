# Windows CLI protection probe

RIID-5971, parent RIID-5900. This is a measurement tool, not a CLI auth helper.
The [custody contract](../../docs/30-architecture/cli-auth-custody.md) remains
authoritative. The separately packaged Windows helper and administrator registration are described in [the Windows package instructions](../../packaging/windows-cli-custody/README.md).

## What it measures

The probe uses the built-in Microsoft Software Key Storage Provider. It creates
three random, current-user test keys without overwrite, machine scope, existing-key
enumeration or production credentials. All operations that could require UI use
`NCRYPT_SILENT_FLAG`. There is no interactive fallback.

1. An exportable positive control first performs the identical private export,
   validates the P-256 private blob shape and zeroes the temporary buffer. Without
   this success, the probe cannot treat an unsupported export as a policy refusal.
2. The baseline requests nonexportable, signing-only P-256. It checks property
   readback, a real private-export attempt, public-key shape and a real signature.
   Signing is repeated after reopening and in a separate process. Successful
   silent use demonstrates why nonexportability alone is not user presence.
   Export denial accepts only `NTE_PERM` or the Software KSP result observed in CI,
   `NTE_NOT_SUPPORTED`, after the positive control succeeds.
3. The candidate additionally requests strong/high UI protection before
   finalization. A silent finalization refusal is recorded as an interactive
   setup requirement, not proof of protection on later use. If finalization
   succeeds, the probe reads policy back and attempts silent signing through
   the original handle, a reopened handle and a separate process.
4. Only the keys created by this invocation are deleted. Their absence is
   checked before reporting successful measurement. Cleanup failure fails the
   run. No private/public keys, signatures, key names or credentials are printed.

The JSON receipt always has `production_supported: false`. Exit zero means the
measurement completed with its baseline and cleanup intact. Candidate states
such as `silent_use_allowed` are negative product findings, not a failed probe.
Unknown failures remain inconclusive; they do not count as user confirmation.

## Run

Use PowerShell 7 and an isolated disposable Windows test user or the Windows CI job. Do not run
against a user's real CLI installation. From a Visual Studio x64 Native Tools
prompt with the Windows SDK:

```powershell
pwsh -NoProfile -File native/cli-auth-helper-windows/probe/run.ps1
```

The script builds under a fresh temporary directory, runs the silent probe with
a bounded timeout, validates the receipt, writes `out/windows-cli-protection-probe.json`,
and removes its temporary executables. The CI artifact also records runner image
and architecture metadata. This evidence covers the named runner, not all Windows
Desktop versions or NSIS/MSIX packages.

## Remaining acceptance

Interactive setup and the actual kind of prompt, repeated operations before and
after user confirmation, provider cache behavior, credential unwrap, policy
weakening, damaged/replaced keys, publisher/process trust, installer rollback,
and real server authentication are unverified. P-256 is signing-only; no token
storage design is inferred from it. No DPAPI-plus-dialog fallback or new RSA
server wire is introduced. A candidate that permits silent private-key use is
not suitable for the required user-presence boundary.

## Microsoft contracts

- [UI policy](https://learn.microsoft.com/en-us/windows/win32/api/ncrypt/ns-ncrypt-ncrypt_ui_policy)
- [Key properties and export policy](https://learn.microsoft.com/en-us/windows/win32/seccng/key-storage-property-identifiers)
- [Silent finalization](https://learn.microsoft.com/en-us/windows/win32/api/ncrypt/nf-ncrypt-ncryptfinalizekey)
- [Silent signing](https://learn.microsoft.com/en-us/windows/win32/api/ncrypt/nf-ncrypt-ncryptsignhash)
- [Key creation without overwrite](https://learn.microsoft.com/en-us/windows/win32/api/ncrypt/nf-ncrypt-ncryptcreatepersistedkey)
- [Deletion and handle lifetime](https://learn.microsoft.com/en-us/windows/win32/api/ncrypt/nf-ncrypt-ncryptdeletekey)

## Hand off a verified ZIP to a Windows administrator

Use a trusted checkout of this release verifier. For each new release and each
rollback, obtain the approved ZIP and registration script SHA-256 values,
publisher certificate fingerprint, architecture, version and commit from the
release operator independently of the download. Use the local path to the
downloaded archive for `Archive`. Only use an elevated native PowerShell session
for an approved installation. Run both steps in that same session.

The default check reports success as text. To avoid manually copying three
digests into the administrator command, request a parameter map instead.
The check only examines files in a temporary directory. It cannot install a
release, authorize an update or change the selected CLI.

```powershell
$approved = @{
    Archive = $downloadedZip
    ArchiveSha256 = $approvedZipHash
    RegistrationSha256 = $approvedScriptHash
    PublisherCertificateSha256 = $approvedPublisher
    Arch = $approvedArch  # amd64 or arm64
    Version = $approvedVersion
    Revision = $approvedCommit
}
```

Before scheduling an update, check the current candidate and recovery ZIP
together. Use two independent records with the seven fields shown above.
Select the previous working release from deployment history. Keep both ZIPs
and each release's approved publisher and hashes available during rollout.

```powershell
& .\native\cli-auth-helper-windows\Test-RiidoUpdatePlan.ps1 -Arch $approvedArch -Candidate $approved -Rollback $previousApproval
```

This check verifies each ZIP separately and rejects identical ZIPs, repackaged
copies of the same executable pair, and mixed architectures. It cannot prove
the previous build worked on this PC. It returns no installation parameters.
For installation, run the single ZIP check for the chosen release.

```powershell
$pins = $null
$pins = & .\native\cli-auth-helper-windows\Test-RiidoReleaseZip.ps1 @approved -RegistrationParameters
```

Stop on any error. Keep the map in this shell only. After approval, check that
the device is idle and no results are being delivered. If status is unknown,
defer registration. Use the independently verified, extracted package in an
administrator-controlled folder. In native, elevated PowerShell, verify the
registration script again before the separate installation step. Use a fresh
check for every package, including a rollback. Never register one image alone.

```powershell
if ($pins -isnot [hashtable] -or $pins.Count -ne 3) { throw 'Verify this ZIP first.' }
$scriptPath = Join-Path $packageDirectory 'windows-custody/Register-RiidoCliCustody.ps1'
try {
    if ((Get-FileHash -LiteralPath $scriptPath -Algorithm SHA256 -ErrorAction Stop).Hash -ne $approved.RegistrationSha256) {
        throw 'Unexpected registration script.'
    }
    & $scriptPath @pins
} finally { $pins = $null }
```

The installer verifies the copied executables again. Use the registered CLI as
a standard user and check the existing login before considering recovery.
