package securecredential

import (
	"context"
	"strings"
)

type SameDeviceRecoveryProof struct {
	Resource       string `json:"resource"`
	ClientID       string `json:"client_id"`
	InstallationID string `json:"installation_id"`
	KeyFingerprint string `json:"key_fingerprint"`
	DeviceID       string `json:"expected_device_id"`
	OwnerID        string `json:"owner_principal_id"`
	RequestID      string `json:"request_id"`
	NextHash       string `json:"next_secret_hash"`
	RecoveryHash   string `json:"recovery_hash"`
}

func (SameDeviceRecoveryProof) String() string     { return "[redacted same-device recovery]" }
func (p SameDeviceRecoveryProof) GoString() string { return p.String() }

func (p SameDeviceRecoveryProof) message(key InstallationPublicKey) ([]byte, error) {
	if _, err := key.publicKey(); err != nil {
		return nil, err
	}
	if (p.Resource != "https://monolith.api.riido.io" && p.Resource != "https://monolith.riido.io") || p.ClientID != "riido-cli" || !deviceLinkID(p.InstallationID) || !deviceLinkID(p.OwnerID) ||
		p.KeyFingerprint != key.KeyFingerprint || len(p.DeviceID) != 36 || !strings.HasPrefix(p.DeviceID, "dev_") || strings.Trim(p.DeviceID[4:], "0123456789abcdef") != "" {
		return nil, ErrUnavailable
	}
	if _, err := installationURLBytes(p.RequestID, 32); err != nil {
		return nil, err
	}
	fp, err := installationHash(p.KeyFingerprint)
	if err != nil {
		return nil, err
	}
	next, err := installationHash(p.NextHash)
	if err != nil {
		return nil, err
	}
	recovery, err := installationHash(p.RecoveryHash)
	if err != nil {
		return nil, err
	}
	return installationFrame([]byte("riido-cli-same-device-recovery.v1"), []byte(p.Resource), []byte(p.ClientID), []byte(p.InstallationID), fp,
		[]byte(p.DeviceID), []byte(p.OwnerID), []byte(p.RequestID), next, recovery), nil
}

func (s *Store) SignSameDeviceRecovery(ctx context.Context, key InstallationPublicKey, p SameDeviceRecoveryProof) (string, error) {
	if s == nil {
		return "", ErrUnavailable
	}
	msg, err := p.message(key)
	if err != nil {
		return "", err
	}
	return s.signedInstallationMessage(ctx, key, p.Resource, "installation-same-device-recovery-proof", p, msg)
}
