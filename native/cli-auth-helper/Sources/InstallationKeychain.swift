import Foundation
import Security
import LocalAuthentication
import CryptoKit

struct ProtectedInstallationKeyStore: InstallationKeyStore {
    func ensureKey(scope: InstallationScope) throws -> Data {
        try scope.validate()
        let (context, owned) = installationContext()
        defer { if owned { context.invalidate() } }
        let registration = InstallationKeyRegistration(
            reserve: { try InstallationKeyLock().acquire(key: scope.storageKey) },
            load: { try find(scope: scope, context: context) },
            create: { try create(scope: scope, context: context) }, publicBytes: publicBytes)
        return try registration.ensure()
    }

    func existingKey(scope: InstallationScope) throws -> Data {
        try scope.validate()
        let (context, owned) = installationContext()
        defer { if owned { context.invalidate() } }
        let matches = try find(scope: scope, context: context)
        if matches.isEmpty { throw HelperFailure.notFound }
        guard matches.count == 1 else { throw HelperFailure.unavailable }
        return try publicBytes(matches[0])
    }

    private func create(scope: InstallationScope, context: LAContext) throws -> SecKey {
        var privateAttributes: [String: Any] = [
            kSecAttrIsPermanent as String: true,
            kSecAttrIsExtractable as String: false,
            kSecAttrApplicationTag as String: tag(scope),
            kSecAttrAccessGroup as String: SigningPolicy.accessGroup,
            kSecAttrAccessControl as String: try installationAccessControl()
        ]
        privateAttributes[kSecAttrCanSign as String] = true
        let attributes: [String: Any] = [
            kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
            kSecAttrKeySizeInBits as String: 256,
            // Software keys in the Data Protection Keychain always report
            // themselves extractable; only the Secure Enclave keeps the private
            // key in hardware. Macs without one fail closed here.
            kSecAttrTokenID as String: kSecAttrTokenIDSecureEnclave,
            kSecUseDataProtectionKeychain as String: true,
            kSecAttrSynchronizable as String: false,
            kSecUseAuthenticationContext as String: context,
            kSecPrivateKeyAttrs as String: privateAttributes
        ]
        var error: Unmanaged<CFError>?
        if let key = SecKeyCreateRandomKey(attributes as CFDictionary, &error) { return key }
        throw securityFailure(error?.takeRetainedValue())
    }

    func signProof(_ proof: InstallationProof) throws -> Data {
        try proof.validate(now: Date())
        return try sign(scope: proof.scope, message: { try proof.message(publicKey: $0, now: Date()) },
                        validate: { try proof.validate(now: Date()) })
    }

    func signDeviceLinkProof(_ proof: DeviceLinkProof) throws -> Data {
        try proof.validate(now: Date())
        return try sign(scope: proof.scope, message: { try proof.message(publicKey: $0, now: Date()) },
                        validate: { try proof.validate(now: Date()) })
    }

    func signRepairProof(_ proof: InstallationRepairProof) throws -> Data {
        try proof.validate()
        return try sign(scope: proof.scope, message: { try proof.message(publicKey: $0) },
                        validate: { try proof.validate() })
    }

    func signTerminalDecision(_ proof: TerminalDecisionProof) throws -> Data {
        try proof.validate()
        return try sign(scope: proof.scope, reason: proof.reason, message: { try proof.message(publicKey: $0) },
                        validate: { try proof.validate() })
    }

    func signSameDeviceRecovery(_ proof: SameDeviceRecoveryProof) throws -> Data {
        try proof.validate()
        return try sign(scope: proof.scope, message: { try proof.message(publicKey: $0) },
                        validate: { try proof.validate() })
    }

    func signTransferRepairProof(_ proof: InstallationTransferRepairProof) throws -> Data {
        try proof.validate()
        return try sign(scope: proof.scope, message: { try proof.message(publicKey: $0) },
                        validate: { try proof.validate() })
    }

    func signDeviceBootstrapProof(_ proof: DeviceBootstrapProof) throws -> DeviceBootstrapSignature {
        try proof.validate(now: Date())
        let bootDigest = try scopedBootSessionDigest(proof, bootID: currentBootSessionID())
        let signature = try sign(scope: proof.scope,
            message: { try proof.message(publicKey: $0, bootDigest: bootDigest, now: Date()) },
            validate: {
                try proof.validate(now: Date())
                guard try scopedBootSessionDigest(proof, bootID: currentBootSessionID()) == bootDigest else { throw HelperFailure.unavailable }
            })
        return DeviceBootstrapSignature(bootDigest: bootDigest, signature: signature)
    }

    func signDeviceTransferProof(_ proof: DeviceTransferProof) throws -> Data {
        try proof.validate(now: Date())
        return try sign(scope: proof.scope, message: { try proof.message(publicKey: $0, now: Date()) },
                        validate: { try proof.validate(now: Date()) })
    }

    private func sign(scope: InstallationScope, reason: String? = nil, message makeMessage: (Data) throws -> Data,
                      validate: () throws -> Void) throws -> Data {
        let (context, owned) = installationContext(reason: reason)
        defer { if owned { context.invalidate() } }
        let matches = try find(scope: scope, context: context)
        if matches.isEmpty { throw HelperFailure.notFound }
        guard matches.count == 1 else { throw HelperFailure.unavailable }
        let key = matches[0]
        let publicKey = try publicBytes(key)
        let message = try makeMessage(publicKey)
        guard SecKeyIsAlgorithmSupported(key, .sign, .ecdsaSignatureMessageX962SHA256) else { throw HelperFailure.unavailable }
        var error: Unmanaged<CFError>?
        guard let signature = SecKeyCreateSignature(key, .ecdsaSignatureMessageX962SHA256, message as CFData, &error) as Data? else {
            throw securityFailure(error?.takeRetainedValue())
        }
        try validate()
        guard signature.count <= 72,
              let der = try? P256.Signing.ECDSASignature(derRepresentation: signature),
              try installationPublicKey(publicKey).isValidSignature(der, for: message) else { throw HelperFailure.unavailable }
        return signature
    }

    private func tag(_ scope: InstallationScope) -> Data {
        // v2: Secure Enclave keys. A v1 software key from an earlier build is
        // never matched, reused or deleted.
        Data(("io.riido.cli.installation.v2." + scope.storageKey).utf8)
    }
    private func installationContext(reason: String? = nil) -> (LAContext, Bool) {
        if reason == nil, let session = currentAuthenticationSession { return (session.context, false) }
        let context = LAContext()
        context.localizedReason = reason ?? "Verify the Riido CLI installation for your sign-in."
        context.touchIDAuthenticationAllowableReuseDuration = 0
        return (context, true)
    }
    private func find(scope: InstallationScope, context: LAContext) throws -> [SecKey] {
        let query: [String: Any] = [
            kSecClass as String: kSecClassKey,
            kSecAttrKeyClass as String: kSecAttrKeyClassPrivate,
            kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
            kSecAttrApplicationTag as String: tag(scope),
            kSecAttrAccessGroup as String: SigningPolicy.accessGroup,
            kSecAttrTokenID as String: kSecAttrTokenIDSecureEnclave,
            kSecAttrSynchronizable as String: false,
            kSecUseDataProtectionKeychain as String: true,
            kSecUseAuthenticationContext as String: context,
            kSecReturnRef as String: true, kSecMatchLimit as String: kSecMatchLimitAll
        ]
        var result: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        if status == errSecItemNotFound { return [] }
        guard status == errSecSuccess else { throw keychainFailure(status) }
        guard let values = result as? [AnyObject], values.count <= 1,
              values.allSatisfy({ CFGetTypeID($0) == SecKeyGetTypeID() }) else { throw HelperFailure.unavailable }
        // Match-all and checked CF identity prevent arbitrary key selection.
        return values.map { $0 as! SecKey }
    }
    private func publicBytes(_ privateKey: SecKey) throws -> Data {
        guard let attributes = SecKeyCopyAttributes(privateKey) as? [String: Any],
              attributes[kSecAttrKeyClass as String] as? String == kSecAttrKeyClassPrivate as String,
              attributes[kSecAttrKeyType as String] as? String == kSecAttrKeyTypeECSECPrimeRandom as String,
              attributes[kSecAttrKeySizeInBits as String] as? Int == 256,
              attributes[kSecAttrTokenID as String] as? String == kSecAttrTokenIDSecureEnclave as String,
              let key = SecKeyCopyPublicKey(privateKey) else { throw HelperFailure.unavailable }
        var error: Unmanaged<CFError>?
        // Only the public key has an external representation; the private key
        // is never exported, logged, returned or persisted outside Keychain.
        guard let bytes = SecKeyCopyExternalRepresentation(key, &error) as Data? else {
            throw securityFailure(error?.takeRetainedValue())
        }
        _ = try installationPublicKey(bytes)
        return bytes
    }
    private func securityFailure(_ error: CFError?) -> HelperFailure {
        guard let error, CFErrorGetDomain(error) as String == NSOSStatusErrorDomain,
              let code = OSStatus(exactly: CFErrorGetCode(error)) else { return .unavailable }
        return keychainFailure(code)
    }
}
