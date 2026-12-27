package securecredential

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"
)

// An explicit device operation can only use the key registered by a prior
// login. Never route these requests through credential or key creation.
func windowsExistingInstallation(req request, value []byte) (any, error) {
	if !req.Interactive {
		return nil, ErrInteractionRequired
	}
	if err := validateWindowsIntent(req, value); err != nil {
		return nil, err
	}
	expected, err := readWindowsSlot("installation-" + req.Key)
	if err != nil {
		return nil, err
	}
	if _, err := installationHash(string(expected)); err != nil {
		return nil, ErrUnavailable
	}
	return openExistingWindowsKey(req, value, expected)
}

// Validate the exact wire schema before looking up a key. Additional fields,
// aliases and duplicate names must not survive decoding into a Go struct.
func validateWindowsIntent(req request, value []byte) error {
	if len(value) == 0 || len(value) > 8192 || !utf8.Valid(value) {
		return ErrUnavailable
	}
	names := []string{"resource", "client_id"}
	switch req.Operation {
	case "installation-terminal-decision-proof":
		names = append(names, "key_fingerprint", "action", "target_hash", "challenge")
	case "installation-existing-key":
	case "installation-device-link-proof", "installation-device-transfer-proof":
		names = append(names, "installation_id", "intent_id", "challenge_hash", "key_fingerprint", "expected_device_id", "approved_principal_id", "expires_at")
		if req.Operation == "installation-device-transfer-proof" {
			names = append(names, "previous_device_id", "previous_link_revision")
		}
	case "installation-repair-proof", "installation-transfer-repair-proof":
		names = append(names, "request_id", "key_fingerprint", "recovery_hash")
		if req.Operation == "installation-transfer-repair-proof" {
			names = append(names, "original_request_id")
		}
	default:
		return ErrUnavailable
	}
	fields, err := installationObject(value, names...)
	if err != nil || len(fields) != len(names) {
		return ErrUnavailable
	}
	var scope struct {
		Resource string `json:"resource"`
		ClientID string `json:"client_id"`
	}
	if json.Unmarshal(value, &scope) != nil || !installationResource(scope.Resource) || !strings.HasPrefix(scope.Resource, "https://") ||
		scope.ClientID != "riido-cli" || req.Key != installationStorageKey(scope.Resource) {
		return ErrUnavailable
	}
	return nil
}

func windowsIntentMessage(op string, value []byte, pub InstallationPublicKey, now time.Time) (string, []byte, error) {
	switch op {
	case "installation-terminal-decision-proof":
		var proof TerminalDecisionProof
		if json.Unmarshal(value, &proof) != nil {
			return "", nil, ErrUnavailable
		}
		msg, err := proof.message(pub)
		if err != nil {
			return "", nil, err
		}
		return "Confirm Riido CLI action: " + proof.Action, msg, nil
	case "installation-device-link-proof":
		var proof DeviceLinkProof
		if json.Unmarshal(value, &proof) != nil {
			return "", nil, ErrUnavailable
		}
		msg, err := proof.message(pub, now)
		return "Link this device to Riido CLI", msg, err
	case "installation-device-transfer-proof":
		var proof DeviceTransferProof
		if json.Unmarshal(value, &proof) != nil {
			return "", nil, ErrUnavailable
		}
		msg, err := proof.message(pub, now)
		return "Transfer Riido CLI to this device", msg, err
	case "installation-repair-proof":
		var proof InstallationRepairProof
		if json.Unmarshal(value, &proof) != nil {
			return "", nil, ErrUnavailable
		}
		msg, err := proof.message(pub)
		return "Request repair of this Riido CLI connection", msg, err
	case "installation-transfer-repair-proof":
		var proof InstallationTransferRepairProof
		if json.Unmarshal(value, &proof) != nil {
			return "", nil, ErrUnavailable
		}
		msg, err := proof.message(pub)
		return "Request repair of this Riido CLI transfer", msg, err
	default:
		return "", nil, ErrUnavailable
	}
}

func confirmWindowsIntent(req request, value, expected []byte, pub InstallationPublicKey, sign func(string, []byte) ([]byte, error), now func() time.Time) (any, error) {
	if !req.Interactive || pub.KeyFingerprint != string(expected) {
		return nil, ErrUnavailable
	}
	if req.Operation == "installation-existing-key" {
		var nonce [32]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return nil, err
		}
		if _, err := sign("Confirm the existing Riido CLI installation", installationFrame([]byte("riido-cli-confirm-installation.v1"), nonce[:])); err != nil {
			return nil, err
		}
		return pub, nil
	}
	label, msg, err := windowsIntentMessage(req.Operation, value, pub, now())
	if err != nil {
		return nil, err
	}
	sig, err := sign(label, msg)
	if err != nil {
		return nil, err
	}
	// A prompt may outlive the approved link or transfer.
	if _, _, err := windowsIntentMessage(req.Operation, value, pub, now()); err != nil {
		return nil, err
	}
	return map[string]string{"algorithm": InstallationKeyAlgorithm, "signature": base64.RawURLEncoding.EncodeToString(sig)}, nil
}
