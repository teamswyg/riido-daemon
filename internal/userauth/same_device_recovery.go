package userauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
)

const sameDeviceRecoveryPath = transferPath + "/same-device-recoveries"

// SameDeviceProfile binds the stored installation to exactly one managed profile.
// A custom API endpoint cannot authorize recovery.
func SameDeviceProfile(resource string) string {
	switch resource {
	case "https://monolith.api.riido.io":
		return "staging"
	case "https://monolith.riido.io":
		return "production"
	default:
		return ""
	}
}

func (c *Client) SameDeviceRecovery(ctx context.Context, r BootstrapRequest, signature string) (DeviceLinkApproval, bool, error) {
	var zero DeviceLinkApproval
	if !validDeviceLinkClient(c) || SameDeviceProfile(c.config.Resource) == "" || r.Resource != c.config.Resource || r.ClientID != "riido-cli" ||
		!deviceLinkRandom(r.RequestID) || !deviceLinkRandom(r.RecoverySecret) {
		return zero, false, linkFailure("BOOTSTRAP_INVALID_REQUEST")
	}
	path := sameDeviceRecoveryPath + "/poll"
	body := map[string]string{"request_id": r.RequestID, "installation_id": r.InstallationID, "key_fingerprint": r.KeyFingerprint, "owner_principal_id": r.OwnerID, "expected_device_id": r.DeviceID, "next_secret_hash": r.NextHash}
	switch {
	case signature != "":
		if !validInstallationSignature(signature) || r.ExpectedExpiresAt != "" {
			return zero, false, linkFailure("BOOTSTRAP_INVALID_REQUEST")
		}
		hash := sha256.Sum256([]byte(r.RecoverySecret))
		body["signature"] = signature
		body["recovery_hash"] = hex.EncodeToString(hash[:])
		path = sameDeviceRecoveryPath
	default:
		body["recovery_secret"] = r.RecoverySecret
		if r.ExpectedExpiresAt != "" {
			path = sameDeviceRecoveryPath + "/renew"
			body["expected_expires_at"] = r.ExpectedExpiresAt
		}
	}
	raw, status, err := c.deviceLinkPOST(ctx, path, body, "")
	if err != nil {
		return zero, false, err
	}
	if status != 200 {
		if status == 404 && path == sameDeviceRecoveryPath+"/poll" {
			fields, err := deviceLinkObject(raw, "error", "error_description")
			var reply struct {
				Error       string `json:"error"`
				Description string `json:"error_description"`
			}
			if err == nil && decodeDeviceLink(fields, &reply) == nil && reply.Error == "unknown_recovery" {
				return zero, false, nil
			}
		}
		return zero, false, deviceLinkHTTPError(status, raw, false)
	}
	fields, err := deviceLinkObject(raw, "request_id", "state", "expires_at")
	var a DeviceLinkApproval
	if err != nil || decodeDeviceLink(fields, &a) != nil || a.RequestID != r.RequestID || a.ExpiresAt <= 0 {
		return zero, false, linkFailure("BOOTSTRAP_INVALID_RESPONSE")
	}
	switch a.State {
	case "pending", "approved", "expired", "issued", "prepared", "complete":
		return a, true, nil
	}
	return zero, false, linkFailure("BOOTSTRAP_INVALID_RESPONSE")
}
