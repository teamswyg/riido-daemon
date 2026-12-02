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
Only the matching registered release can serve credentials.

The public signing identity and a release signed with it must be supplied for
distribution. The unsigned CI archive cannot be registered. Acceptance requires
a physical interactive Windows account, native policy/denial/caching checks,
staging OAuth login, refresh and logout. NSIS/MSIX and unattended services need
separate integration.
