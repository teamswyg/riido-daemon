# CLI protected credential helper

This macOS-only helper is private IPC for the standalone Riido CLI. It does not
require Riido Desktop to be running or signed in. It is not a daemon endpoint and
must never be invoked from an agent run as a silent user-credential fallback.
The owning public contract is `docs/30-architecture/cli-surface.riido.json`.

The helper accepts exactly one bounded JSON document on stdin and returns one
JSON document on stdout. Stdout is a private pipe that may contain credentials;
the parent must never forward it to a terminal, logs, diagnostics, or evidence.
Requests and responses have `version: 1`. Requests contain `operation`
(`status`, `load`, `save`, `delete`, `access-load`, `access-save`,
`access-delete`, `confirm`), an opaque `key`, and `interactive`. Only
`save` and `access-save` accept `value`, a base64-encoded opaque blob of at most 32 KiB. The whole
request is at most 64 KiB. Keys are 16–128 URL-safe ASCII characters; the Go
caller owns issuer/account/environment/grant binding and must use a digest.
Storage responses contain `data.present` and, for load only, `data.value`.
`confirm` returns only `data.confirmed: true`; presence metadata, credential
values, false or missing confirmation are never accepted as verification.
Errors contain only a fixed code and a fixed message; no raw OS error or input.

Every operation performs signature/bundle preflight. The only accepted team is
`3PVV8DQPL6`, the public signing team in riido-desktop `package.json` at main
`5396a5df68ec81685067d06d5ebcf1741e1ead61`. The bundle/signing identifier is
`io.riido.cli-auth-helper`, with dedicated access group
`3PVV8DQPL6.io.riido.cli-auth-helper`. The helper must be packaged in a signed,
hardened-runtime `.app` with an authorized embedded provisioning profile.
Unsigned/ad-hoc/no-profile builds fail closed without contacting the keychain.
A terminal on stdin or stdout is also refused; this is a private-pipe protocol.
The parent must independently verify the helper path, signature, identifier and
team, hardened runtime and absence of unsafe debugging/injection entitlements
*before* sending secrets. A helper cannot authenticate itself to its caller.

RIID-6014 access grant item: `access-load`, `access-save` (value at most 8 KiB)
and `access-delete` keep only the current OAuth access grant (session ID,
access token, expiry, token type, scope and binding; never the refresh token,
recovery secret or installation key) under the separate service
`io.riido.cli.userauth.access.v1`. That item uses
`kSecAttrAccessibleWhenUnlockedThisDeviceOnly` without `.userPresence`, is not
synchronized and stays in the helper access group. Its operations never show
UI and never trigger the session confirmation, so a command whose access token
is still valid needs no Touch ID; refresh, login and installation-key signing
still read the protected items below. The Go store clears this item before every
protected save and rewrites it afterwards, leaves it empty while a refresh
rotation is pending and deletes it before the protected credential. Older helpers answer `INVALID_REQUEST`, which
the CLI treats as no cache.

Storage uses the data-protection keychain, `.userPresence`, and
`kSecAttrAccessibleWhenUnlockedThisDeviceOnly`. There is no file-based keychain,
plaintext, process-environment or Credential Manager fallback. Noninteractive
requests use an LAContext with interaction forbidden. Status never retrieves
credential bytes. The current implementation has no Windows equivalent; it is
not evidence that Windows or user-presence QA passed.

Apple TN3137 explains why biometric protection needs the data-protection
keychain and app-like packaging for a command-line executable with restricted
entitlements:
https://developer.apple.com/documentation/technotes/tn3137-on-mac-keychains
https://developer.apple.com/documentation/technotes/tn3125-inside-code-signing-provisioning-profiles
https://developer.apple.com/documentation/security/restricting-keychain-item-accessibility

Build: `native/cli-auth-helper/build.sh <output-directory>`. This only compiles an
unsigned development bundle and does not sign, install, or publish it.
Run fixture tests: `native/cli-auth-helper/test.sh`. Tests use fake storage and
never read or write a real keychain. A compiled unsigned helper is also checked
for a sanitized preflight refusal. Signed/profiled synthetic-item QA must still
prove user confirmation, denial, locked state, no-UI refusal, rotation and
removal before the production CLI can claim this storage capability.


### Credential delivery and live process identity

The CLI starts the helper with an empty stdin pipe, keeps the child unreaped, and uses the system `/usr/bin/codesign` to dynamically check that PID with an explicit Apple anchor, Team ID and helper identifier, plus hardened runtime and entitlement policy. Only then does it write any request bytes. Path inspection alone is not a trust boundary in the supported user-writable installation. Failed verification or cancellation closes stdin and terminates/reaps the child. The trusted helper must not exec another program after validation.

A synthetic path-swap regression reproduces the pre-fix credential delivery and now refuses it before any credential bytes are written. This is a negative boundary test, not valid signed-helper acceptance. The current OS's Apple system-process probes did not provide a positive equivalent to a signed Riido helper. Real helper signature/profile/dynamic verification/user-presence QA remains held by the user.

The `.userPresence` access control protects later reads of stored credentials; first `SecItemAdd` and metadata-only status are not proof of a user-presence check before a fresh OAuth exchange or first API call. Standalone login now requires `Status -> EnsureInstallationKey -> installation intent -> browser/PKCE -> typed proof -> token exchange -> Whoami -> save`, including account replacement. `EnsureInstallationKey` performs this fresh confirmation before public-key access; login does not call `ConfirmUserPresence` separately and prompt twice before the browser. The independent `confirm` operation remains available. `confirm` does not access the keychain. It refuses noninteractive input before OS verification and uses a fresh `LAContext` with `.deviceOwnerAuthentication` and no authentication reuse for each request. The bounded wait invalidates the context on completion or timeout. Its fixed `TIMED_OUT` error preserves CLI timeout exit 6; user cancellation remains exit 3 and missing protection exit 8. A process without a GUI login session (SSH, launchd, a background job) gets `INTERACTION_REQUIRED` (exit 3) instead of missing protection, because the helper is installed correctly and only the OS prompt cannot be shown. The parent applies the same two-minute confirmation bound across signing and child execution. Denial, cancellation, timeout, missing support, or invalid response cannot open a browser or replace an existing credential. This explicit OS confirmation source contract still does not prove signed-helper acceptance or server-verifiable installation binding.


### Command session: one confirmation per command

An interactive CLI command starts the helper once with the single argument
`--session` and keeps it for the rest of that command (`SharedSession`, set only
when `--no-input` is absent). The same path check and unreaped live-process
verification run before the first request byte. Requests and responses are the
same version 1 documents, newline-delimited, each at most 64 KiB; every request
still runs signing preflight and the normal decoder. The helper creates one
`LAContext` and, before the first protected operation (anything but `status`
and the `access-*` operations),
evaluates `.deviceOwnerAuthentication` on it once. Later loads, saves, deletes,
installation-key lookups and proof signatures in the same command pass that
context (`kSecUseAuthenticationContext`), so a command asks for Touch ID or the
password once instead of once per keychain access. `confirm` in a session is
that same single confirmation. A noninteractive request is refused with
`INTERACTION_REQUIRED` inside a session. The session ends on stdin EOF (also on
CLI exit), after 128 requests or after 10 minutes; the context is invalidated on
exit. A failed or cancelled round trip kills the helper, and the next request
normally starts a new session with a new confirmation. Optional workspace renewals only use the original verified session and stop if it closes. `--no-input` commands and other
callers keep the one-request-per-process mode with interaction forbidden.

### Release bundle metadata

`RIIDO_CLI_RELEASE_VERSION=vX.Y.Z native/cli-auth-helper/build.sh <output-directory> <arm64|x86_64>` embeds the exact release string in `Info.plist` as `RiidoCLIReleaseVersion` **before signing**. Without the variable an unsigned development build uses `development`. Keep the plist in XML format for the portable archive validator. The Apple numeric bundle versions are separate from this exact release binding.

The release packager accepts an already signed bundle through `RIIDO_CLI_AUTH_HELPER_BUNDLE` only on a macOS host targeting Darwin. It copies the complete bundle into a fresh package, checks pinned identity/hardening/entitlements for every Mach-O slice, generates `CLI_AUTH_HELPER.json`, and verifies the unpacked copy again. Production tag releases require the helper. An operator prepares signed, notarized inputs with `scripts/prepare-macos-release-input.sh` and uploads them to a draft release before pushing its tag. The macOS CI lane verifies the signed source revision, version, architecture, Apple identity and stapled ticket before rebuilding the daemon. Signing credentials stay on the signing host. No automatic authentication or protected credential access is introduced; user-presence and installation-binding acceptance remain separate gates.

### Typed installation key and proof (source implementation)

`installation-key` and `installation-proof` reuse the private version-1 pipe and
dynamic process verification. Both require `interactive: true`. Their `value`
is base64 flat JSON; the outer `key` is the SHA-256 hex of the length-prefixed
domain `riido-cli-installation-key.v1`, canonical API resource and `riido-cli`.
The key request has only `resource` and `client_id`. The proof request additionally
has `installation_intent`, `challenge_hash`, `key_fingerprint`, `code`,
`redirect_uri`, `code_challenge`, `state`, and integral Unix-second `expires_at`.
All fields are mandatory; duplicate, extra, null, noncanonical and expired inputs
are rejected. Constants fix the algorithm, S256 and read scope.

Installation keys use a separate keychain key class/tag from stored OAuth grants.
The helper reuses a permanent P-256 non-extractable key, protected by this-device
user-presence access control. Logout touches only the credential item. The key
operation confirms fresh OS presence before creation/public-key access. Proof
uses a fresh keychain authentication context and verifies its own key fingerprint.
Only public key material and typed proof signatures leave the helper. No generic
signature, private-key export, key deletion or account-triggered rotation exists.
Software keys do not use the Secure-Enclave-only privateKeyUsage flag.

The proof format matches monolith `installation-proof-v1.json`: uint32 big-endian
length prefix per field, domain/authorization_code/resource/client/intent/raw
challenge SHA256/raw key fingerprint/SHA256(code)/redirect/PKCE/S256/SHA256(state)/
read/Unix expiry. Signature is P-256 SHA256 ASN.1 DER, not raw ES256 R||S.
Source fixtures never touch real Keychain or a user dialog. Actual signed helper
acceptance and full CLI-to-server login are separate, unfinished gates.

First-key creation is serialized inside the helper, including direct private-IPC
callers. Keychain ApplicationTag is not a unique primary key: ApplicationLabel
also participates and differs for each random public key. The helper holds an
empty advisory lock under the OS account home (not HOME/TMPDIR), re-reads inside
it, creates at most one key, and verifies the persisted match again. Match-all
queries require exactly one key for reuse/signing; ambiguous state is unavailable
and is never silently repaired or reduced to an arbitrary first match. The lock
checks UID, mode, symlink/hardlink and inode identity, waits at most five seconds,
and releases without deleting the lock file. This coordinates trusted helpers;
same-UID denial of service is outside the user-presence credential boundary.
Official key uniqueness: https://developer.apple.com/documentation/security/ksecclasskey
https://developer.apple.com/documentation/security/ksecattrapplicationlabel


### Typed device link proof

`installation-device-link-proof` uses the same verified private pipe and the
existing protected installation key. Its closed payload is `resource`, `client_id`,
`installation_id`, `intent_id`, `challenge_hash`, `key_fingerprint`,
`expected_device_id`, `approved_principal_id`, and `expires_at`. The resource
must be HTTPS and the client must be `riido-cli`. Expiry is the exact canonical
UTC RFC3339Nano string from the server; fractional digits are never rounded.
Unlike the OAuth proof, both digests are framed lowercase hex text. The domain
is `riido-cli-device-link.v1` and the operation is `link`, matching control-plane.

This operation requires interactive OS authentication, loads exactly one existing
protected key, and checks key identity and expiry before signing and expiry again
after authentication. It never creates or rotates a missing key or touches OAuth
credentials. The Go caller independently verifies the returned DER signature.
The intent must originate in the authenticated installation-link flow. A local
signature is not evidence of server approval or permission: the server checks
device owner, immutable binding, consumption and current execution policy.
The public link/daemon IPC consumers, actual signed-helper QA and deployment
remain separate work; synthetic fixtures do not replace those acceptance gates.


### Existing installation key lookup

`installation-existing-key` accepts the same exact resource/client scope as `installation-key`,
with interactive OS confirmation and live helper verification. It only queries an existing key
and returns its public key/fingerprint. Missing or ambiguous keys fail closed; the operation never
calls registration/ensure/create and has no credential read, signing, delete or replacement path.
Older helpers reject the new operation and must not be retried through `installation-key`.
This additive private opcode does not change existing response shapes or enable unsupported platforms.
Explicit link preparation and proof-required signing can use it, while original receipt recovery
must proceed without requiring a key lookup or a running daemon.

### Release startup probe

`--preflight` runs the existing signing preflight before constructing any credential
store or authentication session. It emits exactly `riido-cli-helper-preflight.v1`
and exits successfully only when the check passes. It never reads Keychain items,
requests user presence or contacts a service. This proves OS execution and signing
readiness; it does not prove login or installation binding.

The release packaging tool also compares the actual signing certificate with the
embedded profile's authorized certificates. See the release contract in
[`release-artifacts.riido.json`](../../docs/30-architecture/release-artifacts.riido.json).
