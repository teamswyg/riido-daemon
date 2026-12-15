import Foundation

struct TerminalDecisionProof: Decodable {
    let resource, clientID, keyFingerprint, action, targetHash, challenge: String

    enum CodingKeys: String, CodingKey {
        case resource, clientID = "client_id", keyFingerprint = "key_fingerprint"
        case action, targetHash = "target_hash", challenge
    }

    var scope: InstallationScope { InstallationScope(resource: resource, clientID: clientID) }

    var reason: String {
        switch action {
        case "comment-once": return "이번 댓글 또는 답글 작성을 한 번 허용합니다."
        case "session-once": return "이번 외부 세션 작업을 한 번 허용합니다."
        case "trash-delete": return "선택한 휴지통 항목을 영구 삭제합니다."
        case "attachment-delete": return "첨부 파일을 영구 삭제합니다."
        case "workspace-create": return "워크스페이스를 만듭니다."
        case "workspace-rename": return "워크스페이스 이름을 변경합니다."
        case "team-create": return "팀을 만듭니다."
        case "team-rename": return "팀 이름을 변경합니다."
        default: return ""
        }
    }

    func validate() throws {
        try scope.validate()
        guard !reason.isEmpty else { throw HelperFailure.invalid }
        _ = try installationDecodeURL(challenge, count: 32)
        for hash in [keyFingerprint, targetHash] { _ = try installationDecodeDigest(hash) }
    }

    func message(publicKey: Data) throws -> Data {
        try validate()
        _ = try installationPublicKey(publicKey)
        guard installationHex(installationDigest(publicKey)) == keyFingerprint else { throw HelperFailure.invalid }
        return installationFrame(["riido-cli-terminal-decision.v1", resource, clientID, keyFingerprint,
                                  action, targetHash, challenge].map { Data($0.utf8) })
    }

    static func decode(_ bytes: Data) throws -> Self {
        let object = try flatJSONObject(bytes, maximum: 8192)
        let keys: Set<String> = ["resource", "client_id", "key_fingerprint", "action", "target_hash", "challenge"]
        guard Set(object.keys) == keys, let proof = try? JSONDecoder().decode(Self.self, from: bytes)
        else { throw HelperFailure.invalid }
        try proof.validate()
        return proof
    }
}

extension InstallationKeyStore {
    func signTerminalDecision(_ proof: TerminalDecisionProof) throws -> Data { throw HelperFailure.unavailable }
}
