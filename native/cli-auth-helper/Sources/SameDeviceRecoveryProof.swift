import Foundation

struct SameDeviceRecoveryProof: Decodable {
    let resource, clientID, installationID, keyFingerprint: String
    let deviceID, ownerID, requestID, nextHash, recoveryHash: String

    enum CodingKeys: String, CodingKey {
        case resource, clientID = "client_id", installationID = "installation_id", keyFingerprint = "key_fingerprint"
        case deviceID = "expected_device_id", ownerID = "owner_principal_id", requestID = "request_id"
        case nextHash = "next_secret_hash", recoveryHash = "recovery_hash"
    }

    var scope: InstallationScope { InstallationScope(resource: resource, clientID: clientID) }

    func validate() throws {
        try scope.validate()
        guard resource == "https://monolith.api.riido.io" || resource == "https://monolith.riido.io",
              deviceLinkID(installationID), deviceLinkID(ownerID),
              deviceID.utf8.count == 36, deviceID.hasPrefix("dev_"),
              deviceID.utf8.dropFirst(4).allSatisfy({ (48...57).contains($0) || (97...102).contains($0) })
        else { throw HelperFailure.invalid }
        _ = try installationDecodeURL(requestID, count: 32)
        for hash in [keyFingerprint, nextHash, recoveryHash] { _ = try installationDecodeDigest(hash) }
    }

    func message(publicKey: Data) throws -> Data {
        try validate()
        _ = try installationPublicKey(publicKey)
        guard installationHex(installationDigest(publicKey)) == keyFingerprint else { throw HelperFailure.invalid }
        return installationFrame([Data("riido-cli-same-device-recovery.v1".utf8), Data(resource.utf8), Data(clientID.utf8),
            Data(installationID.utf8), try installationDecodeDigest(keyFingerprint), Data(deviceID.utf8),
            Data(ownerID.utf8), Data(requestID.utf8), try installationDecodeDigest(nextHash), try installationDecodeDigest(recoveryHash)])
    }

    static func decode(_ bytes: Data) throws -> Self {
        let object = try flatJSONObject(bytes, maximum: 8192)
        let keys: Set<String> = ["resource","client_id","installation_id","key_fingerprint","expected_device_id",
            "owner_principal_id","request_id","next_secret_hash","recovery_hash"]
        guard Set(object.keys) == keys, let proof = try? JSONDecoder().decode(Self.self, from: bytes)
        else { throw HelperFailure.invalid }
        try proof.validate()
        return proof
    }
}

extension UnavailableInstallationKeyStore {
    func signSameDeviceRecovery(_ proof: SameDeviceRecoveryProof) throws -> Data { throw HelperFailure.unavailable }
}
