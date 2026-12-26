package securecredential

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
)

const accessPrefix = `{"schema_version":"riido-cli-access.v1","grant":{"session_id":"test","access_token":"synthetic","expires_at":"2030-01-01T00:00:00Z","token_type":"Bearer"`

const (
	bindingPrefix  = `"resource":"https://example.test","client_id":"riido-cli","account_id":"test","key_fingerprint":"test","auth_origin":`
	browserBinding = `,"binding":{` + bindingPrefix + `"browser"`
)

func TestWindowsCustodyRejectedAccessSchema(t *testing.T) {
	for _, field := range []string{browserBinding + "}", `,"scope":"read","binding":{` + bindingPrefix + `"desktop"}`} {
		if !validCachedAccess([]byte(accessPrefix + field + "}}")) {
			t.Error("rejected valid bound access")
		}
	}
	if !validCachedAccess([]byte(strings.Replace(accessPrefix, "2030-01-01T00:00:00Z", "2000-01-01T00:00:00.123456789Z", 1) + "}}")) {
		t.Error("rejected expired access required for renewal checks")
	}
	for _, extra := range []string{`"refresh_token":"x"`, `"session_token":"x"`, `"pending":{}`, `"account_id":"again"`} {
		if validCachedAccess([]byte(accessPrefix + browserBinding + "," + extra + "}}}")) {
			t.Errorf("accepted unexpected binding field %s", extra)
		}
	}
	for _, invalid := range []string{
		accessPrefix + `,"scope":{"refresh_token":"x"}`,
		accessPrefix + `,"binding":{}`,
		strings.Replace(accessPrefix, `"test"`, `1`, 1),
		strings.Replace(accessPrefix, `"synthetic"`, `{"session_token":"x"}`, 1),
		strings.Replace(accessPrefix, `"synthetic"`, `""`, 1),
		strings.Replace(accessPrefix, "2030-01-01T00:00:00Z", "invalid", 1),
		strings.Replace(accessPrefix, "Bearer", "other", 1),
		accessPrefix + strings.Replace(browserBinding, `"browser"`, `"unknown"`, 1) + "}",
		accessPrefix + strings.Replace(browserBinding, `"account_id":"test"`, `"account_id":{"pending":{}}`, 1) + "}",
	} {
		if validCachedAccess([]byte(invalid + "}}")) {
			t.Errorf("accepted malformed synthetic grant %s", invalid)
		}
	}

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
	malformed := []byte(accessPrefix + browserBinding + `,"refresh_token":"x"}}}`)
	if _, err := windowsCachedAccess(request{Key: key, Operation: "access-save"}, malformed); err == nil {
		t.Fatal("overwrote rejected access with nested renewal data")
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
	// Simulate malformed data already sealed by an older helper.
	invalidBlob, err := protectAccessItem(slot, malformed, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := setRegistryBinary(slot, invalidBlob); err != nil {
		t.Fatal(err)
	}
	if got, err := windowsCachedAccess(request{Key: key, Operation: "access-load"}, nil); !errors.Is(err, ErrUnavailable) || got != nil {
		t.Fatal("returned malformed access from a legacy slot")
	}
	if _, err := windowsCachedAccess(request{Key: key, Operation: "access-delete"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := readWindowsSlot(slot); !errors.Is(err, ErrNotFound) {
		t.Fatal("cache slot remained after logout")
	}
}
