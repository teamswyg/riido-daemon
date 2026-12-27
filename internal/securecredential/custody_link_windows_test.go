package securecredential

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestWindowsCustodyExistingInstallation(t *testing.T) {
	key, transfer, _ := transferFixture(t)
	resource := "https://" + strings.ToLower(rand.Text()) + ".invalid"
	transfer.Resource = resource
	slot := installationStorageKey(resource)
	repair := InstallationRepairProof{Resource: resource, ClientID: "riido-cli", RequestID: strings.Repeat("A", 43), KeyFingerprint: key.KeyFingerprint, RecoveryHash: strings.Repeat("c", 64)}
	retry := InstallationTransferRepairProof{Resource: resource, ClientID: repair.ClientID, RequestID: repair.RequestID, OriginalRequestID: strings.Repeat("B", 42) + "A", KeyFingerprint: key.KeyFingerprint, RecoveryHash: repair.RecoveryHash}
	for _, prefix := range []string{"installation-", "grant-", "access-"} {
		if _, err := readWindowsSlot(prefix + slot); !errors.Is(err, ErrNotFound) {
			t.Fatal("test needs unused slots")
		}
	}
	for op, v := range map[string]any{
		"installation-existing-key":          map[string]string{"resource": resource, "client_id": "riido-cli"},
		"installation-device-link-proof":     transfer.DeviceLinkProof,
		"installation-device-transfer-proof": transfer,
		"installation-repair-proof":          repair,
		"installation-transfer-repair-proof": retry,
	} {
		t.Run(op, func(t *testing.T) {
			payload, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			req := request{Version: 1, Operation: op, Key: slot, Value: base64.StdEncoding.EncodeToString(payload)}
			for _, interactive := range []bool{false, true} {
				req.Interactive = interactive
				wire, err := json.Marshal(req)
				if err != nil {
					t.Fatal(err)
				}
				want := ErrInteractionRequired
				if interactive {
					want = ErrNotFound
				}
				if data, err := windowsRequest(wire); data != nil || !errors.Is(err, want) {
					t.Fatalf("interactive=%t: got %v, want %v", interactive, err, want)
				}
			}
			for _, prefix := range []string{"installation-", "grant-", "access-"} {
				if _, err := readWindowsSlot(prefix + slot); !errors.Is(err, ErrNotFound) {
					t.Fatal("operation wrote a missing slot")
				}
			}
		})
	}
}
