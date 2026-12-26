package securecredential

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"testing"
)

const accessPrefix = `{"schema_version":"riido-cli-access.v1","grant":{"session_id":"test","access_token":"synthetic","expires_at":"2030-01-01T00:00:00Z","token_type":"Bearer"`

func TestWindowsCustodyRejectedAccessSchema(t *testing.T) {
	for _, field := range []string{"", `,"rejected":true`, `,"rejected":false`} {
		if !validCachedAccess([]byte(accessPrefix + field + "}}")) {
			t.Errorf("rejected valid access marker %s", field)
		}
	}
	for _, field := range []string{`"rejected":"true"`, `"rejected":null`, `"rejected":1`, `"rejected":true,"rejected":false`, `"refresh_token":"x"`, `"session_token":"x"`, `"recovery_secret":"x"`} {
		if validCachedAccess([]byte(accessPrefix + "," + field + "}}")) {
			t.Errorf("accepted invalid field %s", field)
		}
	}
}

func TestWindowsCustodyRejectionRoundTrip(t *testing.T) {
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(rand.Text())))
	slot := "access-" + key
	if _, err := readWindowsSlot(slot); !errors.Is(err, ErrNotFound) {
		t.Fatal("expected unused cache slot")
	}
	t.Cleanup(func() {
		if err := setRegistryBinary(slot, nil); err != nil {
			t.Error(err)
		}
	})
	raw := []byte(accessPrefix + `,"rejected":true}}`)
	if _, err := windowsCachedAccess(request{Key: key, Operation: "access-save"}, raw); err != nil {
		t.Fatal(err)
	}
	sealed, err := readWindowsSlot(slot)
	if err != nil || len(sealed) == 0 || bytes.Contains(sealed, []byte("synthetic")) {
		t.Fatal("expected sealed item")
	}
	if _, err := protectAccessItem(slot+"-other", sealed, true); err == nil {
		t.Fatal("unexpected access across slots")
	}
	data, err := windowsCachedAccess(request{Key: key, Operation: "access-load"}, nil)
	value, ok := data.(map[string]any)
	if err != nil || !ok || value["value"] != base64.StdEncoding.EncodeToString(raw) {
		t.Fatal("lost rejected access marker")
	}
	if _, err := windowsCachedAccess(request{Key: key, Operation: "access-delete"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := readWindowsSlot(slot); !errors.Is(err, ErrNotFound) {
		t.Fatal("cache slot remained after logout")
	}
}
