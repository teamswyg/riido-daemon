package securecredential

import "context"

type TerminalDecisionProof struct {
	Resource       string `json:"resource"`
	ClientID       string `json:"client_id"`
	KeyFingerprint string `json:"key_fingerprint"`
	Action         string `json:"action"`
	TargetHash     string `json:"target_hash"`
	Challenge      string `json:"challenge"`
}

func (TerminalDecisionProof) String() string     { return "[redacted terminal decision]" }
func (p TerminalDecisionProof) GoString() string { return p.String() }

func (p TerminalDecisionProof) message(key InstallationPublicKey) ([]byte, error) {
	if _, err := key.publicKey(); err != nil {
		return nil, err
	}
	if !installationResource(p.Resource) || p.ClientID != "riido-cli" || p.KeyFingerprint != key.KeyFingerprint {
		return nil, ErrUnavailable
	}
	switch p.Action {
	case "comment-once", "session-once", "trash-delete", "attachment-delete", "workspace-create", "workspace-rename", "team-create", "team-rename":
	default:
		return nil, ErrUnavailable
	}
	if _, err := installationHash(p.TargetHash); err != nil {
		return nil, err
	}
	if _, err := installationURLBytes(p.Challenge, 32); err != nil {
		return nil, err
	}
	return installationFrame([]byte("riido-cli-terminal-decision.v1"), []byte(p.Resource), []byte(p.ClientID), []byte(p.KeyFingerprint), []byte(p.Action), []byte(p.TargetHash), []byte(p.Challenge)), nil
}

func (s *Store) SignTerminalDecision(ctx context.Context, key InstallationPublicKey, p TerminalDecisionProof) (string, error) {
	if s == nil {
		return "", ErrUnavailable
	}
	msg, err := p.message(key)
	if err != nil {
		return "", err
	}
	return s.signedInstallationMessage(ctx, key, p.Resource, "installation-terminal-decision-proof", p, msg)
}
