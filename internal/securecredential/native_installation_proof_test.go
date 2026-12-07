package securecredential

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

func TestNativeInstallationProofScope(t *testing.T) {
	key, proof, read := installationGolden(t)
	now := time.Unix(proof.ExpiresAt-60, 0)
	slot := installationStorageKey(proof.Resource)
	seen := map[string]bool{}
	for _, scope := range []string{"", "comment:write", "session:write", "work:write"} {
		proof.Scope = scope
		raw, err := json.Marshal(proof)
		if err != nil {
			t.Fatal(err)
		}
		got, err := nativeInstallationProof(slot, raw)
		if err != nil || got.Scope != scope {
			t.Fatalf("parse %q: %v", scope, err)
		}
		msg, err := got.message(key, now)
		if err != nil || seen[string(msg)] || (scope == "") != bytes.Equal(msg, read) {
			t.Fatalf("signed scope %q", scope)
		}
		seen[string(msg)] = true
		if _, err := nativeInstallationProof("another-slot", raw); err == nil {
			t.Fatal("accepted wrong slot")
		}
	}
	proof.Scope = ""
	raw, _ := json.Marshal(proof)
	for _, extra := range []string{`"scope":""`, `"scope":"read"`, `"scope":null`, `"scope":"admin"`, `"scope":"comment:write","scope":"session:write"`} {
		malformed := append(bytes.Clone(raw[:len(raw)-1]), []byte(","+extra+"}")...)
		if _, err := nativeInstallationProof(slot, malformed); err == nil {
			t.Errorf("accepted %s", extra)
		}
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	delete(fields, "state")
	fields["scope"] = "comment:write"
	incomplete, _ := json.Marshal(fields)
	if _, err := nativeInstallationProof(slot, incomplete); err == nil {
		t.Fatal("missing field in write proof")
	}
}
