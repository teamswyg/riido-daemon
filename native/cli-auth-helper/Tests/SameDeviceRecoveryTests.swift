import CryptoKit
import Foundation

// Only fixture stores may omit the operation. The production signer must implement it.
extension InstallationKeyStore {
    func signSameDeviceRecovery(_ proof: SameDeviceRecoveryProof) throws -> Data { throw HelperFailure.unavailable }
}

func runSameDeviceRecoveryTests() {
    let fixture = try! JSONSerialization.jsonObject(with: Data(contentsOf: URL(fileURLWithPath: CommandLine.arguments[1]))) as! [String:Any]
    let publicKey = try! installationDecodeURL(fixture["PublicKey"] as! String,count: 65)
    var payload = ["resource":"https://monolith.api.riido.io","client_id":"riido-cli","installation_id":"fixture-installation",
        "key_fingerprint":fixture["KeyFingerprint"] as! String,"expected_device_id":"dev_"+String(repeating:"3",count:32),
        "owner_principal_id":"fixture-owner","request_id":String(repeating:"A",count:43),"next_secret_hash":String(repeating:"5",count:64),
        "recovery_hash":String(repeating:"6",count:64)]
    func decode() throws -> SameDeviceRecoveryProof {try SameDeviceRecoveryProof.decode(JSONSerialization.data(withJSONObject:payload))}
    // Exercise the wire format and the protected-operation hook, not only the frame.
    final class Keys: InstallationKeyStore {
        let key = P256.Signing.PrivateKey()
        var calls = 0
        var missing = false
        func ensureKey(scope: InstallationScope) throws -> Data { fatalError("must not create a key") }
        func signProof(_ proof: InstallationProof) throws -> Data { fatalError("wrong proof purpose") }
        func signSameDeviceRecovery(_ proof: SameDeviceRecoveryProof) throws -> Data {
            if missing { throw HelperFailure.notFound }
            let message = try proof.message(publicKey: key.publicKey.x963Representation)
            calls += 1
            return try key.signature(for: message).derRepresentation
        }
    }
    let keys = Keys()
    let pub = keys.key.publicKey
    var verified = 0
    var handler = RequestHandler(preflight: {}, store: FakeStore(), confirm: {}, installationKeys: keys)
    handler.beforeProtected = { request in
        guard request.interactive else { throw HelperFailure.interactionRequired }
        verified += 1
    }
    for origin in ["https://monolith.api.riido.io", "https://monolith.riido.io"] {
        var fields = payload
        fields["resource"] = origin
        fields["key_fingerprint"] = installationHex(installationDigest(pub.x963Representation))
        let scope = InstallationScope(resource: origin, clientID: "riido-cli")
        func request(_ fields: [String: String], interactive: Bool = true, key: String? = nil) -> Data {
            let data = try! JSONSerialization.data(withJSONObject: fields)
            return try! JSONSerialization.data(withJSONObject: [
                "version": 1, "operation": "installation-same-device-recovery-proof", "key": key ?? scope.storageKey,
                "interactive": interactive, "value": data.base64EncodedString()
            ])
        }
        let before = keys.calls
        let prompts = verified
        var invalid = fields
        invalid["extra"] = "unexpected"
        check(!handler.handle(request(invalid)).ok, "reject unknown fields")
        check(!handler.handle(request(fields, key: String(repeating: "0", count: 64))).ok, "reject other scope")
        check(handler.handle(request(fields, interactive: false)).error?.code == "INTERACTION_REQUIRED", "requires owner")
        check(verified == prompts && before == keys.calls, "no prompt or signing on invalid input")
        let response = handler.handle(request(fields))
        check(response.ok && response.data?.algorithm == installationAlgorithm && keys.calls == before + 1 &&
              verified == prompts + 1, "interactive same-device proof dispatched once")
        let text = response.data?.signature ?? ""
        guard let der = try? installationDecodeURL(text, count: text.utf8.count * 3 / 4),
              let signature = try? P256.Signing.ECDSASignature(derRepresentation: der) else {
            check(false, "expected recovery signature")
            continue
        }
        func message(_ fields: [String: String]) throws -> Data {
            try SameDeviceRecoveryProof.decode(JSONSerialization.data(withJSONObject: fields)).message(publicKey: pub.x963Representation)
        }
        check(pub.isValidSignature(signature, for: try! message(fields)), "verify recovery proof")
        var changed = fields
        changed["owner_principal_id"] = "different-owner"
        check(!pub.isValidSignature(signature, for: try! message(changed)), "signature binds owner")
        changed = fields
        changed["key_fingerprint"] = String(repeating: "0", count: 64)
        check(!handler.handle(request(changed)).ok, "reject different installation")
        keys.missing = true
        check(!handler.handle(request(fields)).ok && keys.calls == before + 1, "missing key fails closed")
        keys.missing = false
    }
    let message = try! decode().message(publicKey:publicKey)
    check(installationHex(installationDigest(message))=="5477be7153066baf385906b5d112bf48e70fcb51950096a748bf7c6f998ce451","same-device proof matches server/CLI frame")
    payload["resource"]="https://monolith.riido.io"
    let production = try! decode().message(publicKey:publicKey)
    check(installationHex(installationDigest(production))=="6852b41087e171dc9274335227195c2fec81c63c3301a7b49101d0f12ba22d4b","same-device production frame matches CLI")
    for resource in ["https://monolith.riido.io/", "https://example.test"] {
        payload["resource"]=resource
        check((try? decode()) == nil,"same-device recovery rejects other resources")
    }
}
