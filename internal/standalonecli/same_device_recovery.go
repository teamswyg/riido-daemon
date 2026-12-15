package standalonecli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type SameDeviceKey interface {
	ExistingInstallationKey(context.Context, string) (securecredential.InstallationPublicKey, error)
	SignSameDeviceRecovery(context.Context, securecredential.InstallationPublicKey, securecredential.SameDeviceRecoveryProof) (string, error)
}

// The protected helper signs only introduction of this device. Polls and native
// admission use the journal's secret and cannot open a new consent.
func (s *Service) DesktopSameDeviceRecovery(ctx context.Context, op string, raw []byte, signer SameDeviceKey) (any, error) {
	if s.origin != "https://monolith.api.riido.io" || signer == nil {
		return nil, linkError("BOOTSTRAP_INVALID_REQUEST")
	}
	if op == "same-key" {
		key, err := signer.ExistingInstallationKey(ctx, s.origin)
		if err != nil {
			return nil, err
		}
		return map[string]string{"key_fingerprint": key.KeyFingerprint}, nil
	}
	if op != "same-request" && op != "same-restart" {
		return nil, linkError("BOOTSTRAP_INVALID_REQUEST")
	}
	r, err := userauth.ParseBootstrapRequest(raw, op == "same-restart")
	if err != nil || r.Resource != s.origin {
		return nil, linkError("BOOTSTRAP_INVALID_REQUEST")
	}
	state, found, err := s.client.SameDeviceRecovery(ctx, r, "")
	if err != nil || found {
		return state, err
	}
	if op != "same-request" {
		return nil, linkError("BOOTSTRAP_INVALID_REQUEST")
	}
	key, err := signer.ExistingInstallationKey(ctx, s.origin)
	if err != nil {
		return nil, err
	}
	if key.KeyFingerprint != r.KeyFingerprint {
		return nil, linkError("LINK_BINDING_MISMATCH")
	}
	hash := sha256.Sum256([]byte(r.RecoverySecret))
	proof := securecredential.SameDeviceRecoveryProof{Resource: r.Resource, ClientID: r.ClientID, InstallationID: r.InstallationID, KeyFingerprint: key.KeyFingerprint, DeviceID: r.DeviceID, OwnerID: r.OwnerID, RequestID: r.RequestID, NextHash: r.NextHash, RecoveryHash: hex.EncodeToString(hash[:])}
	signature, err := signer.SignSameDeviceRecovery(ctx, key, proof)
	if err != nil {
		return nil, err
	}
	if _, _, err = s.client.SameDeviceRecovery(ctx, r, signature); err != nil {
		return nil, err
	}
	return s.SameDeviceAdmission(ctx, r)
}

func (s *Service) SameDeviceAdmission(ctx context.Context, r userauth.BootstrapRequest) (userauth.DeviceLinkApproval, error) {
	if r.Resource != s.origin || r.ExpectedExpiresAt != "" {
		return userauth.DeviceLinkApproval{}, linkError("BOOTSTRAP_INVALID_REQUEST")
	}
	result, found, err := s.client.SameDeviceRecovery(ctx, r, "")
	if err != nil {
		return result, err
	}
	if !found {
		return result, linkError("BOOTSTRAP_INVALID_REQUEST")
	}
	return result, nil
}
