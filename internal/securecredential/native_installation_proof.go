package securecredential

import "encoding/json"

// Native brokers accept a fixed proof shape. An absent scope has the original
// read-only wire format; an explicit empty or unknown scope is invalid.
func nativeInstallationProof(slot string, raw []byte) (InstallationProof, error) {
	const required = 10
	fields, err := installationObject(raw, "resource", "client_id", "installation_intent", "challenge_hash", "key_fingerprint", "code", "redirect_uri", "code_challenge", "state", "expires_at", "scope")
	var proof InstallationProof
	if err != nil || json.Unmarshal(raw, &proof) != nil || slot != installationStorageKey(proof.Resource) {
		return proof, ErrUnavailable
	}
	if _, ok := fields["scope"]; ok {
		if len(fields) != required+1 || (proof.Scope != "comment:write" && proof.Scope != "session:write") {
			return proof, ErrUnavailable
		}
	} else if len(fields) != required {
		return proof, ErrUnavailable
	}
	return proof, nil
}
