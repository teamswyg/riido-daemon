import Foundation
import LocalAuthentication
import Security

if CommandLine.arguments.dropFirst().first == "--installation-lock-probe" { exit(installationLockProbe()) }

var failures = 0
func check(_ condition: @autoclosure () -> Bool, _ message: String) {
    if !condition() { failures += 1; fputs("FAIL: \(message)\n", stderr) }
}
final class FakeStore: CredentialStore {
    var calls = [String]()
    var value: Data? = Data("fixture-only".utf8)
    func status(key: String, interactive: Bool) throws -> Bool {
        calls.append("status"); return value != nil
    }
    func load(key: String, interactive: Bool) throws -> Data {
        calls.append("load")
        guard let value else { throw HelperFailure.notFound }; return value
    }
    func save(key: String, value: Data, interactive: Bool) throws {
        calls.append("save"); self.value = value
    }
    func delete(key: String, interactive: Bool) throws { calls.append("delete"); value = nil }
}
let key = "fixture_account_key_5900"
func request(_ operation: String, value: String? = nil, interactive: Bool = false) -> Data {
    var json: [String: Any] = ["version": 1, "operation": operation, "key": key, "interactive": interactive]
    if let value { json["value"] = value }
    return try! JSONSerialization.data(withJSONObject: json)
}
let store = FakeStore()
var confirmCalls = 0
let handler = RequestHandler(preflight: {}, store: store, confirm: { confirmCalls += 1 })
check(handler.handle(request("status")).data?.present == true, "status sees presence")
check((try? protectedItemPresence(errSecInteractionNotAllowed)) == true, "protected credential counts as present without UI")
check((try? protectedItemPresence(errSecSuccess)) == true, "readable attributes count as present")
check((try? protectedItemPresence(errSecItemNotFound)) == false, "missing credential is absent")
check((try? protectedItemPresence(errSecUserCanceled)) == nil, "other keychain failures stay failures")

final class CountingPresence: PresenceContext {
    var evaluations = 0
    func evaluate(_ completion: @escaping (Bool, Error?) -> Void) { evaluations += 1; completion(true, nil) }
    func invalidate() {}
}
do {
    let presence = CountingPresence()
    let session = AuthenticationSession(verifier: UserPresenceVerifier(makeContext: { presence }))
    let sessionStore = FakeStore()
    var sessionHandler = RequestHandler(preflight: {}, store: sessionStore, confirm: { try session.ensureVerified() })
    sessionHandler.beforeProtected = { request in
        guard request.interactive else { throw HelperFailure.interactionRequired }
        try session.ensureVerified()
    }
    check(sessionHandler.handle(request("status", interactive: true)).ok && presence.evaluations == 0, "session status never asks")
    check(sessionHandler.handle(request("load", interactive: true)).ok, "session load")
    check(sessionHandler.handle(request("save", value: Data("rotated".utf8).base64EncodedString(), interactive: true)).ok, "session save")
    check(sessionHandler.handle(request("load", interactive: true)).ok, "session second load")
    for _ in 0..<97 {
        check(sessionHandler.handle(request("load", interactive: true)).ok, "workspace renewal load")
    }
    check(presence.evaluations == 1, "login and 19 renewals share one OS confirmation")
    check(sessionHandler.handle(request("confirm", interactive: true)).data?.confirmed == true, "session confirm")
    check(presence.evaluations == 1, "one OS confirmation per session")
    check(sessionHandler.handle(request("load")).error?.code == "INTERACTION_REQUIRED", "session refuses noninteractive protected requests")
}
final class FakeAccessCache: AccessCacheStore {
    var value: Data?
    func load(key: String) throws -> Data { guard let value else { throw HelperFailure.notFound }; return value }
    func save(key: String, value: Data) throws { self.value = value }
    func delete(key: String) throws { value = nil }
}
do {
    // RIID-6014: the access grant item never asks for user presence, also in
    // session mode and for noninteractive requests.
    let presence = CountingPresence()
    let session = AuthenticationSession(verifier: UserPresenceVerifier(makeContext: { presence }))
    var accessHandler = RequestHandler(preflight: {}, store: FakeStore(), confirm: { try session.ensureVerified() })
    let cache = FakeAccessCache()
    accessHandler.accessCache = cache
    accessHandler.beforeProtected = { request in
        guard request.interactive else { throw HelperFailure.interactionRequired }
        try session.ensureVerified()
    }
    check(accessHandler.handle(request("access-load")).error?.code == "NOT_FOUND", "missing access grant")
    check(accessHandler.handle(request("access-save", value: Data("grant".utf8).base64EncodedString())).ok, "access save")
    let grant = accessHandler.handle(request("access-load"))
    check(grant.ok && Data(base64Encoded: grant.data?.value ?? "") == Data("grant".utf8), "access load")
    check(accessHandler.handle(request("access-delete")).ok && cache.value == nil, "access delete")
    check(presence.evaluations == 0, "access grant never asks for user presence")
    check(accessHandler.handle(request("load")).error?.code == "INTERACTION_REQUIRED", "protected load still needs presence")
    check(accessHandler.handle(request("access-save", value: Data(repeating: 7, count: 8193).base64EncodedString())).error?.code == "INVALID_REQUEST", "access value bound")
    check(accessHandler.handle(request("access-load", value: "eA==")).error?.code == "INVALID_REQUEST", "access load takes no value")
    check(RequestHandler(preflight: {}, store: FakeStore(), confirm: {}).handle(request("access-load")).error?.code == "UNAVAILABLE", "no access cache by default")
}
func lineOutcome(_ reader: inout SessionLineReader) -> String {
    do {
        guard let line = try reader.next() else { return "EOF" }
        return String(decoding: line, as: UTF8.self)
    } catch { return "ERROR" }
}
do {
    var chunks = [Data("one\ntw".utf8), Data("o\n".utf8)]
    var reader = SessionLineReader(read: { _ in chunks.isEmpty ? nil : chunks.removeFirst() })
    check(lineOutcome(&reader) == "one", "session first line")
    check(lineOutcome(&reader) == "two", "session second line across reads")
    check(lineOutcome(&reader) == "EOF", "session ends at EOF")
    var unterminatedChunks = [Data("{}".utf8)]
    var unterminated = SessionLineReader(read: { _ in unterminatedChunks.isEmpty ? nil : unterminatedChunks.removeFirst() })
    check(lineOutcome(&unterminated) == "ERROR", "unterminated request is rejected")
    var big = SessionLineReader(read: { _ in Data(repeating: 65, count: 4096) })
    check(lineOutcome(&big) == "ERROR", "oversized request is rejected")
}
check(store.calls == ["status"], "status never loads bytes")
check(handler.handle(request("status")).data?.value == nil, "status omits secret")
let loaded = handler.handle(request("load"))
check(loaded.ok && Data(base64Encoded: loaded.data?.value ?? "") == store.value, "load private value")
let marker = "not-a-token"
check(handler.handle(request("save", value: Data(marker.utf8).base64EncodedString())).ok, "save")
check(store.value == Data(marker.utf8), "save exact bytes")
check(handler.handle(request("delete")).ok && store.value == nil, "delete")
check(handler.handle(request("load")).error?.code == "NOT_FOUND", "missing mapping")
let beforeInvalid = store.calls.count
for invalid in [Data(), Data("{}".utf8), request("unknown"), request("save"), request("save", value: "%%%%"), request("load", value: "eA=="), Data(repeating: 32, count: 65537)] {
    check(handler.handle(invalid).error?.code == "INVALID_REQUEST", "invalid request")
}
check(store.calls.count == beforeInvalid, "invalid request never touches store")
let blocked = RequestHandler(preflight: { throw HelperFailure.unavailable }, store: store, confirm: { confirmCalls += 1 })
let denied = blocked.handle(request("load"))
check(denied.error?.code == "UNAVAILABLE", "failed preflight")
check(store.calls.count == beforeInvalid, "failed preflight never touches store")
let encoded = String(data: try! JSONEncoder().encode(denied), encoding: .utf8)!
check(!encoded.contains(marker), "error never serializes private value")
check(handler.handle(request("save", value: Data(repeating: 7, count: 32769).base64EncodedString())).error?.code == "INVALID_REQUEST", "value bound")
var validEntitlements: [String: Any] = [
    "com.apple.application-identifier": SigningPolicy.accessGroup,
    "keychain-access-groups": [SigningPolicy.accessGroup]
]
func acceptsSignature(team: String = SigningPolicy.team, identifier: String = SigningPolicy.identifier,
                      adHoc: Bool = false, hardened: Bool = true, profile: Bool = true,
                      entitlements: [String: Any] = validEntitlements) -> Bool {
    do {
        try SigningPolicy.validate(identifier: identifier, team: team, entitlements: entitlements,
                                   adHoc: adHoc, hardened: hardened, profilePresent: profile)
        return true
    } catch { return false }
}
check(acceptsSignature(), "expected signing metadata")
check(!acceptsSignature(team: "OTHERTEAM"), "reject other developer team")
check(!acceptsSignature(identifier: "io.attacker.helper"), "reject other binary")
check(!acceptsSignature(adHoc: true), "reject ad hoc")
check(!acceptsSignature(hardened: false), "require hardened runtime")
check(!acceptsSignature(profile: false), "require embedded profile")
for name in ["get-task-allow", "com.apple.security.get-task-allow",
             "com.apple.security.cs.disable-library-validation", "com.apple.security.cs.allow-unsigned-executable-memory",
             "com.apple.security.cs.allow-dyld-environment-variables",
             "com.apple.security.cs.disable-executable-page-protection", "com.apple.security.cs.allow-jit"] {
    var entitlements = validEntitlements; entitlements[name] = true
    check(!acceptsSignature(entitlements: entitlements), "reject unsafe entitlement")
}
var extraGroup = validEntitlements
extraGroup["keychain-access-groups"] = [SigningPolicy.accessGroup, "3PVV8DQPL6.other"]
check(!acceptsSignature(entitlements: extraGroup), "dedicated keychain access group")
for replacement in ["../fixture_account_5900", "short", String(repeating: "x", count: 129), "한글계정키는허용하지않음"] {
    var object = try! JSONSerialization.jsonObject(with: request("status")) as! [String: Any]
    object["key"] = replacement
    check(handler.handle(try! JSONSerialization.data(withJSONObject: object)).error?.code == "INVALID_REQUEST", "opaque bounded key")
}
var extra = try! JSONSerialization.jsonObject(with: request("status")) as! [String: Any]
extra["debug"] = true
check(handler.handle(try! JSONSerialization.data(withJSONObject: extra)).error?.code == "INVALID_REQUEST", "reject unknown fields")
for failure in [HelperFailure.interactionRequired, .cancelled, .notFound] {
    let refused = RequestHandler(preflight: { throw failure }, store: store, confirm: { confirmCalls += 1 }).handle(request("load"))
    check(refused.error?.code == failure.code && refused.data == nil, "sanitized refusal")
}
let beforeConfirm = store.calls.count
let confirmation = handler.handle(request("confirm", interactive: true))
check(confirmation.ok && confirmation.data?.confirmed == true, "explicit first-login confirmation is supported")
check(confirmation.data?.present == nil && confirmation.data?.value == nil, "confirmation contains no credential evidence")
check(confirmCalls == 1, "interactive confirmation invokes OS verifier exactly once")
check(handler.handle(request("confirm")).error?.code == "INTERACTION_REQUIRED", "no-input confirmation refuses")
check(confirmCalls == 1, "no-input does not invoke OS verifier")
check(blocked.handle(request("confirm", interactive: true)).error?.code == "UNAVAILABLE", "signature preflight before confirmation")
check(confirmCalls == 1, "signature failure does not invoke OS verifier")
check(handler.handle(request("confirm", value: "eA==", interactive: true)).error?.code == "INVALID_REQUEST", "confirm rejects credential input")
for failure in [HelperFailure.cancelled, .interactionRequired, .unavailable] {
    let refusing = RequestHandler(preflight: {}, store: store, confirm: { throw failure })
    check(refusing.handle(request("confirm", interactive: true)).error?.code == failure.code, "confirmation refusal is sanitized")
}
let confirmJSON = String(data: try! JSONEncoder().encode(confirmation), encoding: .utf8)!
check(!confirmJSON.contains("present") && !confirmJSON.contains("value"), "confirm JSON has no storage fields")
check(store.calls.count == beforeConfirm, "confirmation never accesses keychain storage")
final class FakePresenceContext: PresenceContext {
    var calls = 0
    var invalidations = 0
    var callback: ((Bool, Error?) -> Void)?
    var response: (Bool, Error?)? = (true, nil)
    func evaluate(_ completion: @escaping (Bool, Error?) -> Void) {
        calls += 1
        callback = completion
        if let response { completion(response.0, response.1) }
    }
    func invalidate() { invalidations += 1 }
}
var contexts = [FakePresenceContext]()
let verifier = UserPresenceVerifier(makeContext: {
    let context = FakePresenceContext()
    contexts.append(context)
    return context
})
for _ in 0..<2 { do { try verifier.confirm() } catch { check(false, "fresh confirmation succeeds") } }
check(contexts.count == 2 && contexts.allSatisfy { $0.calls == 1 && $0.invalidations == 1 }, "fresh context per confirmation and no cache")
for (code, expected) in [(LAError.Code.userCancel, "CANCELLED"), (.appCancel, "CANCELLED"), (.systemCancel, "CANCELLED"), (.authenticationFailed, "INTERACTION_REQUIRED"), (.notInteractive, "INTERACTION_REQUIRED"), (.invalidContext, "UNAVAILABLE")] {
    let context = FakePresenceContext()
    context.response = (false, LAError(code))
    do { try UserPresenceVerifier(makeContext: { context }).confirm(); check(false, "OS refusal must throw") }
    catch let failure as HelperFailure { check(failure.code == expected, "OS refusal mapping") }
    catch { check(false, "OS error escaped") }
    check(context.invalidations == 1, "refusal invalidates context")
}
for response: (Bool, Error?) in [(false, nil), (true, LAError(.userCancel)), (false, NSError(domain: "private-native-error", code: 1))] {
    let context = FakePresenceContext()
    context.response = response
    do { try UserPresenceVerifier(makeContext: { context }).confirm(); check(false, "ambiguous response cannot confirm") }
    catch is HelperFailure {} catch { check(false, "raw OS error escaped") }
    check(context.invalidations == 1, "invalid response invalidates context")
}
let timedOut = FakePresenceContext()
timedOut.response = nil
let started = Date()
do { try UserPresenceVerifier(timeout: 0.01, makeContext: { timedOut }).confirm(); check(false, "missing reply times out") }
catch let failure as HelperFailure { check(failure.code == "TIMED_OUT", "timeout refuses separately from cancellation") }
catch { check(false, "timeout error escaped") }
check(Date().timeIntervalSince(started) < 2 && timedOut.invalidations == 1, "bounded wait invalidates context")
timedOut.callback?(true, nil)
check(timedOut.invalidations == 1, "late success cannot reopen confirmation")
let installationRequest = try! JSONSerialization.data(withJSONObject: [
    "version": 1, "operation": "installation-key", "key": "08eba32e93e89b49cbed7c040f8de7dba724391c4015de3baaa78d9dad03957f", "interactive": true,
    "value": Data("{\"resource\":\"https://api.example.test\",\"client_id\":\"riido-cli\"}".utf8).base64EncodedString()
])
check(blocked.handle(installationRequest).error?.code == "UNAVAILABLE", "typed installation key reaches signature preflight before key access")
runInstallationTests()
runExistingInstallationKeyTests()
runDeviceLinkTests()
runDeviceLinkSigningTests()
runDeviceBootstrapTests()
runDeviceTransferTests()
runBootSessionTests()
runInstallationRepairTests()
runInstallationTransferRepairTests()
runSameDeviceRecoveryTests()
runInstallationRegistrationTests()
runInstallationLockTests()
// Shared with the CLI and API. Uses the public P-256 generator.
do {
    let key = try installationDecodeURL("BGsX0fLhLEJH-Lzm5WOkQPJ3A32BLeszoPShOUXYmMKWT-NC4v4af5uO5-tKfA-eFivOM1drMV7Oy7ZAaDe_UfU", count: 65)
    let proof = TerminalDecisionProof(
        resource: "https://monolith.api.riido.io", clientID: "riido-cli",
        keyFingerprint: "698bea63dc44a344663ff1429aea10842df27b6b991ef25866b2c6c02cdcc5be", action: "trash-delete",
        targetHash: "42f5025f75a044db6058a16aafb1e7d462dbae73259abb936d5a3c294a8c2f10",
        challenge: "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8")
    let message = try proof.message(publicKey: key)
    check(installationHex(installationDigest(message)) == "348dd66db56895b6995cecca07229f07bd48b774c9d49f2e6457faddf7cd2a74",
          "terminal proof wire format changed")
} catch {
    check(false, "terminal proof fixture rejected")
}
if failures > 0 { exit(1) }
print("PASS: helper protocol fixtures (no real keychain access)")

do {
    var h = RequestHandler(preflight: {}, store: store, confirm: { fatalError("unexpected prompt") })
    let ordinary = FakeAccessCache()
    let renewal = FakeAccessCache()
    h.accessCache = ordinary
    h.renewalStore = renewal
    h.beforeProtected = { _ in fatalError("renewal must not trigger user presence") }
    let data = Data("fixture".utf8).base64EncodedString()
    check(!h.handle(request("session-save", value: data)).ok, "unsigned caller rejected")
    var checks = 0
    h.checkRenewalCaller = { checks += 1 }
    check(h.handle(request("session-load")).error?.code == "NOT_FOUND", "no untrusted save")
    check(h.handle(request("session-save", value: data)).ok, "trusted save")
    check(h.handle(request("session-load")).data?.value == data, "trusted load")
    check(!h.handle(request("access-load")).ok, "session cannot leak to access")
    check(!h.handle(request("session-save", value: "")).ok, "invalid data rejected")
    check(h.handle(request("session-delete")).ok && checks == 4, "every operation checked")
    check(!h.handle(request("session-load")).ok, "renewal deleted")
}
