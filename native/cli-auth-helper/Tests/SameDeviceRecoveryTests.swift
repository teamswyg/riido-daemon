import Foundation

func runSameDeviceRecoveryTests() {
    let fixture = try! JSONSerialization.jsonObject(with: Data(contentsOf: URL(fileURLWithPath: CommandLine.arguments[1]))) as! [String:Any]
    let publicKey = try! installationDecodeURL(fixture["PublicKey"] as! String,count: 65)
    var payload = ["resource":"https://monolith.api.riido.io","client_id":"riido-cli","installation_id":"fixture-installation",
        "key_fingerprint":fixture["KeyFingerprint"] as! String,"expected_device_id":"dev_"+String(repeating:"3",count:32),
        "owner_principal_id":"fixture-owner","request_id":String(repeating:"A",count:43),"next_secret_hash":String(repeating:"5",count:64),
        "recovery_hash":String(repeating:"6",count:64)]
    func decode() throws -> SameDeviceRecoveryProof {try SameDeviceRecoveryProof.decode(JSONSerialization.data(withJSONObject:payload))}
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
