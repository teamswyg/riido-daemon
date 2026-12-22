import Foundation

struct RequestHandler {
    let preflight: () throws -> Void
    let store: CredentialStore
    let confirm: () throws -> Void
    var installationKeys: InstallationKeyStore = UnavailableInstallationKeyStore()
    var accessCache: AccessCacheStore = UnavailableAccessCacheStore()
    var renewalStore: AccessCacheStore = UnavailableAccessCacheStore()
    var checkRenewalCaller: () throws -> Void = verifyRenewalCaller
    var now: () -> Date = Date.init
    // Session mode: confirm once before the first protected operation.
    var beforeProtected: ((HelperRequest) throws -> Void)? = nil
    func handle(_ input: Data) -> HelperResponse {
        do {
            let request = try decode(input)
            try preflight()
            if !RequestHandler.unprotectedOperations.contains(request.operation), let beforeProtected { try beforeProtected(request) }
            let itemStore: AccessCacheStore
            if request.operation.hasPrefix("session-") {
                try checkRenewalCaller()
                itemStore = renewalStore
            } else {
                itemStore = accessCache
            }
            let data: HelperData
            switch request.operation {
            case "status":
                data = HelperData(present: try store.status(key: request.key, interactive: request.interactive))
            case "load":
                let value = try store.load(key: request.key, interactive: request.interactive)
                guard !value.isEmpty, value.count <= 32768 else { throw HelperFailure.unavailable }
                data = HelperData(present: true, value: value.base64EncodedString())
            case "save":
                guard let text = request.value, let value = Data(base64Encoded: text) else { throw HelperFailure.invalid }
                try store.save(key: request.key, value: value, interactive: request.interactive)
                data = HelperData(present: true)
            case "delete":
                try store.delete(key: request.key, interactive: request.interactive)
                data = HelperData(present: false)
            case "access-load", "session-load":
                let value = try itemStore.load(key: request.key)
                guard !value.isEmpty, value.count <= RequestHandler.accessValueLimit else { throw HelperFailure.unavailable }
                data = HelperData(present: true, value: value.base64EncodedString())
            case "access-save", "session-save":
                guard let text = request.value, let value = Data(base64Encoded: text) else { throw HelperFailure.invalid }
                try itemStore.save(key: request.key, value: value)
                data = HelperData(present: true)
            case "access-delete", "session-delete":
                try itemStore.delete(key: request.key)
                data = HelperData(present: false)
            case "confirm":
                guard request.interactive else { throw HelperFailure.interactionRequired }
                try confirm()
                data = HelperData(confirmed: true)
            case "installation-key", "installation-existing-key":
                guard request.interactive else { throw HelperFailure.interactionRequired }
                let scope = try InstallationScope.decode(installationValue(request))
                guard scope.storageKey == request.key else { throw HelperFailure.invalid }
                try confirm()
                let publicKey: Data
                if request.operation == "installation-key" {
                    publicKey = try installationKeys.ensureKey(scope: scope)
                } else {
                    publicKey = try installationKeys.existingKey(scope: scope)
                }
                _ = try installationPublicKey(publicKey)
                data = HelperData(algorithm: installationAlgorithm, publicKey: installationBase64URL(publicKey),
                                  keyFingerprint: installationHex(installationDigest(publicKey)))
            case "installation-proof":
                guard request.interactive else { throw HelperFailure.interactionRequired }
                let proof = try InstallationProof.decode(installationValue(request), now: now())
                guard proof.scope.storageKey == request.key else { throw HelperFailure.invalid }
                let signature = try installationKeys.signProof(proof)
                guard !signature.isEmpty, signature.count <= 72 else { throw HelperFailure.unavailable }
                data = HelperData(algorithm: installationAlgorithm, signature: installationBase64URL(signature))
            case "installation-device-link-proof":
                guard request.interactive else { throw HelperFailure.interactionRequired }
                let proof = try DeviceLinkProof.decode(installationValue(request), now: now())
                guard proof.scope.storageKey == request.key else { throw HelperFailure.invalid }
                let signature = try installationKeys.signDeviceLinkProof(proof)
                try proof.validate(now: now())
                guard !signature.isEmpty, signature.count <= 72 else { throw HelperFailure.unavailable }
                data = HelperData(algorithm: installationAlgorithm, signature: installationBase64URL(signature))
            case "installation-device-transfer-proof":
                guard request.interactive else { throw HelperFailure.interactionRequired }
                let proof = try DeviceTransferProof.decode(installationValue(request), now: now())
                guard proof.scope.storageKey == request.key else { throw HelperFailure.invalid }
                let signature = try installationKeys.signDeviceTransferProof(proof)
                try proof.validate(now: now())
                guard !signature.isEmpty, signature.count <= 72 else { throw HelperFailure.unavailable }
                data = HelperData(algorithm: installationAlgorithm, signature: installationBase64URL(signature))
            case "installation-device-bootstrap-proof":
                guard request.interactive else { throw HelperFailure.interactionRequired }
                let proof = try DeviceBootstrapProof.decode(installationValue(request), now: now())
                guard proof.scope.storageKey == request.key else { throw HelperFailure.invalid }
                let result = try installationKeys.signDeviceBootstrapProof(proof)
                try proof.validate(now: now())
                _ = try proof.framedMessage(bootDigest: result.bootDigest)
                guard !result.signature.isEmpty, result.signature.count <= 72 else { throw HelperFailure.unavailable }
                data = HelperData(algorithm: installationAlgorithm, signature: installationBase64URL(result.signature), bootDigest: result.bootDigest)
            case "installation-repair-proof":
                guard request.interactive else { throw HelperFailure.interactionRequired }
                let proof = try InstallationRepairProof.decode(installationValue(request))
                guard proof.scope.storageKey == request.key else { throw HelperFailure.invalid }
                let signature = try installationKeys.signRepairProof(proof)
                guard !signature.isEmpty, signature.count <= 72 else { throw HelperFailure.unavailable }
                data = HelperData(algorithm: installationAlgorithm, signature: installationBase64URL(signature))
            case "installation-terminal-decision-proof":
                guard request.interactive else { throw HelperFailure.interactionRequired }
                let proof = try TerminalDecisionProof.decode(installationValue(request))
                guard proof.scope.storageKey == request.key else { throw HelperFailure.invalid }
                let signature = try installationKeys.signTerminalDecision(proof)
                guard !signature.isEmpty, signature.count <= 72 else { throw HelperFailure.unavailable }
                data = HelperData(algorithm: installationAlgorithm, signature: installationBase64URL(signature))
            case "installation-same-device-recovery-proof":
                guard request.interactive else { throw HelperFailure.interactionRequired }
                let proof = try SameDeviceRecoveryProof.decode(installationValue(request))
                guard proof.scope.storageKey == request.key else { throw HelperFailure.invalid }
                let signature = try installationKeys.signSameDeviceRecovery(proof)
                guard !signature.isEmpty, signature.count <= 72 else { throw HelperFailure.unavailable }
                data = HelperData(algorithm: installationAlgorithm, signature: installationBase64URL(signature))
            case "installation-transfer-repair-proof":
                guard request.interactive else { throw HelperFailure.interactionRequired }
                let proof = try InstallationTransferRepairProof.decode(installationValue(request))
                guard proof.scope.storageKey == request.key else { throw HelperFailure.invalid }
                let signature = try installationKeys.signTransferRepairProof(proof)
                guard !signature.isEmpty, signature.count <= 72 else { throw HelperFailure.unavailable }
                data = HelperData(algorithm: installationAlgorithm, signature: installationBase64URL(signature))
            default: throw HelperFailure.invalid
            }
            return HelperResponse(ok: true, data: data)
        } catch let failure as HelperFailure {
            return HelperResponse(ok: false, error: failure)
        } catch {
            return HelperResponse(ok: false, error: .unavailable)
        }
    }
    // Operations that never ask for user presence, also in session mode.
    static let unprotectedOperations: Set<String> = ["status", "access-load", "access-save", "access-delete", "session-load", "session-save", "session-delete"]
    static let accessValueLimit = 8192
    private func decode(_ input: Data) throws -> HelperRequest {
        let object = try flatJSONObject(input)
        guard
              Set(object.keys).isSubset(of: ["version", "operation", "key", "interactive", "value"]),
              let request = try? JSONDecoder().decode(HelperRequest.self, from: input),
              request.version == 1,
              ["status", "load", "save", "delete", "access-load", "access-save", "access-delete", "session-load", "session-save", "session-delete", "confirm", "installation-key", "installation-existing-key", "installation-proof", "installation-device-link-proof", "installation-device-transfer-proof", "installation-device-bootstrap-proof", "installation-repair-proof", "installation-transfer-repair-proof", "installation-same-device-recovery-proof", "installation-terminal-decision-proof"].contains(request.operation),
              (16...128).contains(request.key.utf8.count),
              request.key.utf8.allSatisfy({ byte in
                  (65...90).contains(byte) || (97...122).contains(byte) || (48...57).contains(byte) || byte == 45 || byte == 95
              }) else { throw HelperFailure.invalid }
        if ["installation-key", "installation-existing-key", "installation-proof", "installation-device-link-proof", "installation-device-transfer-proof", "installation-device-bootstrap-proof", "installation-repair-proof", "installation-transfer-repair-proof", "installation-same-device-recovery-proof", "installation-terminal-decision-proof"].contains(request.operation) {
            let bytes = try installationValue(request)
            if request.operation == "installation-key" || request.operation == "installation-existing-key" {
                guard try InstallationScope.decode(bytes).storageKey == request.key else { throw HelperFailure.invalid }
            } else if request.operation == "installation-device-link-proof" {
                guard try DeviceLinkProof.decode(bytes, now: now()).scope.storageKey == request.key else { throw HelperFailure.invalid }
            } else if request.operation == "installation-device-transfer-proof" {
                guard try DeviceTransferProof.decode(bytes, now: now()).scope.storageKey == request.key else { throw HelperFailure.invalid }
            } else if request.operation == "installation-device-bootstrap-proof" {
                guard try DeviceBootstrapProof.decode(bytes, now: now()).scope.storageKey == request.key else { throw HelperFailure.invalid }
            } else if request.operation == "installation-terminal-decision-proof" {
                guard try TerminalDecisionProof.decode(bytes).scope.storageKey == request.key else { throw HelperFailure.invalid }
            } else if request.operation == "installation-same-device-recovery-proof" {
                guard try SameDeviceRecoveryProof.decode(bytes).scope.storageKey == request.key else { throw HelperFailure.invalid }
            } else if request.operation == "installation-transfer-repair-proof" {
                guard try InstallationTransferRepairProof.decode(bytes).scope.storageKey == request.key else { throw HelperFailure.invalid }
            } else if request.operation == "installation-repair-proof" {
                guard try InstallationRepairProof.decode(bytes).scope.storageKey == request.key else { throw HelperFailure.invalid }
            } else {
                guard try InstallationProof.decode(bytes, now: now()).scope.storageKey == request.key else { throw HelperFailure.invalid }
            }
        } else if request.operation == "save" {
            guard let text = request.value, let value = Data(base64Encoded: text),
                  !value.isEmpty, value.count <= 32768 else { throw HelperFailure.invalid }
        } else if request.operation == "access-save" || request.operation == "session-save" {
            guard let text = request.value, let value = Data(base64Encoded: text),
                  !value.isEmpty, value.count <= RequestHandler.accessValueLimit else { throw HelperFailure.invalid }
        } else if object.keys.contains("value") { throw HelperFailure.invalid }
        return request
    }
    private func installationValue(_ request: HelperRequest) throws -> Data {
        guard let value = request.value, let bytes = Data(base64Encoded: value),
              !bytes.isEmpty, bytes.count <= 8192, bytes.base64EncodedString() == value else { throw HelperFailure.invalid }
        return bytes
    }
}
