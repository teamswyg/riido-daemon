package securecredential

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// Use a throwaway signer, never a persisted key or a real consent prompt.
// The ordinary client must verify every signature returned by this path.
func TestWindowsCustodyLinkIntent(t *testing.T) {
	pub, transfer, priv := transferFixture(t)
	repair := InstallationRepairProof{Resource: transfer.Resource, ClientID: "riido-cli", RequestID: strings.Repeat("A", 43), KeyFingerprint: pub.KeyFingerprint, RecoveryHash: strings.Repeat("c", 64)}
	retry := InstallationTransferRepairProof{Resource: repair.Resource, ClientID: repair.ClientID, RequestID: repair.RequestID, OriginalRequestID: strings.Repeat("B", 42) + "A", KeyFingerprint: pub.KeyFingerprint, RecoveryHash: repair.RecoveryHash}
	for _, mode := range []string{"ok", "cancel", "expired-in-prompt", "changed-key"} {
		t.Run(mode, func(t *testing.T) {
			var prompts int
			contexts := map[string]bool{}
			store := testStore(func(_ context.Context, _ string, wire []byte) ([]byte, error) {
				var req request
				if json.Unmarshal(wire, &req) != nil || !req.Interactive {
					t.Fatal("expected interactive request")
				}
				value, err := base64.StdEncoding.DecodeString(req.Value)
				if err != nil || validateWindowsIntent(req, value) != nil {
					t.Fatal("unexpected client payload")
				}
				expected := []byte(pub.KeyFingerprint)
				if mode == "changed-key" {
					expected = []byte(strings.Repeat("0", 64))
				}
				now := time.Now()
				result, err := confirmWindowsIntent(req, value, expected, pub, func(label string, msg []byte) ([]byte, error) {
					prompts++
					if label == "" || contexts[label] {
						t.Fatal("missing or repeated intent label")
					}
					contexts[label] = true
					if mode == "cancel" {
						return nil, ErrCancelled
					}
					if mode == "expired-in-prompt" {
						now = now.Add(time.Hour)
					}
					digest := sha256.Sum256(msg)
					return ecdsa.SignASN1(rand.Reader, priv, digest[:])
				}, func() time.Time { return now })
				var buf bytes.Buffer
				if e := writeWindowsResponse(&buf, result, err); e != nil {
					t.Fatal(e)
				}
				return buf.Bytes(), nil
			})
			ctx := t.Context()
			if mode != "expired-in-prompt" {
				got, err := store.ExistingInstallationKey(ctx, transfer.Resource)
				checkWindowsIntent(t, mode, err)
				if mode == "ok" && got != pub {
					t.Fatal("wrong existing installation key")
				}
				_, err = store.SignInstallationRepairProof(ctx, pub, repair)
				checkWindowsIntent(t, mode, err)
				_, err = store.SignInstallationTransferRepairProof(ctx, pub, retry)
				checkWindowsIntent(t, mode, err)
				for _, action := range []string{"comment-once", "session-once", "trash-delete", "attachment-delete", "workspace-create", "workspace-rename", "team-create", "team-rename"} {
					proof := TerminalDecisionProof{Resource: transfer.Resource, ClientID: "riido-cli", KeyFingerprint: pub.KeyFingerprint, Action: action, TargetHash: strings.Repeat("c", 64), Challenge: strings.Repeat("A", 43)}
					_, err = store.SignTerminalDecision(ctx, pub, proof)
					checkWindowsIntent(t, mode, err)
				}
			}
			_, err := store.SignDeviceLinkProof(ctx, pub, transfer.DeviceLinkProof)
			checkWindowsIntent(t, mode, err)
			_, err = store.SignDeviceTransferProof(ctx, pub, transfer)
			checkWindowsIntent(t, mode, err)
			want := 13
			if mode == "changed-key" {
				want = 0
			}
			if mode == "expired-in-prompt" {
				want = 2
			}
			if prompts != want {
				t.Fatalf("got %d confirmation attempts, want %d", prompts, want)
			}
		})
	}
}

func checkWindowsIntent(t *testing.T, mode string, err error) {
	t.Helper()
	var want error
	switch mode {
	case "changed-key", "expired-in-prompt":
		want = ErrUnavailable
	case "cancel":
		want = ErrCancelled
	}
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

func TestWindowsCustodyLinkIntentRefusal(t *testing.T) {
	pub, transfer, _ := transferFixture(t)
	wire, err := json.Marshal(transfer)
	if err != nil {
		t.Fatal(err)
	}
	req := request{Version: 1, Interactive: true, Key: installationStorageKey(transfer.Resource), Operation: "installation-device-transfer-proof"}
	for _, invalid := range [][]byte{
		[]byte(`{"previous_device_id":"repeat",` + string(wire[1:])),
		[]byte(`{"create_if_missing":true,` + string(wire[1:])),
		bytes.Replace(wire, []byte("previous_device_id"), []byte("PreviousDeviceID"), 1),
		bytes.Replace(wire, []byte("riido-cli"), []byte("other"), 1),
		bytes.Replace(wire, []byte("https://"), []byte("http://"), 1),
	} {
		if validateWindowsIntent(req, invalid) == nil {
			t.Fatal("accepted ambiguous transfer")
		}
	}
	other := req
	other.Key = strings.Repeat("f", 64)
	if validateWindowsIntent(other, wire) == nil {
		t.Fatal("wrong installation")
	}
	for _, op := range []string{"installation-existing-key", "installation-device-link-proof", "installation-proof", "installation-repair-proof", "installation-transfer-repair-proof", "installation-terminal-decision-proof", "sign"} {
		other := req
		other.Operation = op
		if validateWindowsIntent(other, wire) == nil {
			t.Fatal("cross-purpose payload", op)
		}
	}
	for _, change := range []func(*DeviceTransferProof){
		func(p *DeviceTransferProof) { p.ExpectedDeviceID = p.PreviousDeviceID },
		func(p *DeviceTransferProof) { p.PreviousLinkRevision = "0" },
		func(p *DeviceTransferProof) { p.ApprovedPrincipalID = "" },
		func(p *DeviceTransferProof) { p.ExpiresAt = "2000-01-01T00:00:00Z" },
		func(p *DeviceTransferProof) { p.KeyFingerprint = strings.Repeat("0", 64) },
	} {
		invalid := transfer
		change(&invalid)
		raw, err := json.Marshal(invalid)
		if err != nil {
			t.Fatal(err)
		}
		if result, err := confirmWindowsIntent(req, raw, []byte(pub.KeyFingerprint), pub, func(string, []byte) ([]byte, error) {
			t.Fatal("invalid transfer reached signer")
			return nil, ErrUnavailable
		}, time.Now); result != nil || !errors.Is(err, ErrUnavailable) {
			t.Fatal("invalid proof accepted")
		}
	}
}

func TestWindowsCustodyTerminalDecisionRefusal(t *testing.T) {
	pub, transfer, _ := transferFixture(t)
	req := request{Version: 1, Key: installationStorageKey(transfer.Resource), Operation: "installation-terminal-decision-proof"}
	proof := TerminalDecisionProof{Resource: transfer.Resource, ClientID: "riido-cli", KeyFingerprint: pub.KeyFingerprint, Action: "trash-delete", TargetHash: strings.Repeat("b", 64), Challenge: strings.Repeat("A", 43)}
	wire, err := json.Marshal(proof)
	if err != nil {
		t.Fatal(err)
	}
	req.Value = base64.StdEncoding.EncodeToString(wire)
	input, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = windowsRequest(input); !errors.Is(err, ErrInteractionRequired) {
		t.Fatalf("unattended decision: %v", err)
	}
	req.Interactive = true
	for _, raw := range [][]byte{
		[]byte(`{"action":"team-create",` + string(wire[1:])),
		bytes.Replace(wire, []byte("target_hash"), []byte("TargetHash"), 1),
		bytes.Replace(wire, []byte("https://"), []byte("http://"), 1),
	} {
		if validateWindowsIntent(req, raw) == nil {
			t.Fatal("accepted ambiguous terminal decision")
		}
	}
	for _, invalid := range [][]byte{
		bytes.Replace(wire, []byte(proof.Action), []byte("unknown"), 1),
		bytes.Replace(wire, []byte(proof.TargetHash), []byte("short"), 1),
		bytes.Replace(wire, []byte(proof.Challenge), []byte("short"), 1),
		bytes.Replace(wire, []byte(proof.KeyFingerprint), []byte(strings.Repeat("0", 64)), 1),
	} {
		_, err := confirmWindowsIntent(req, invalid, []byte(pub.KeyFingerprint), pub, func(string, []byte) ([]byte, error) { t.Fatal("unexpected confirmation"); return nil, nil }, time.Now)
		if err == nil {
			t.Fatal("invalid decision accepted")
		}
	}
}
