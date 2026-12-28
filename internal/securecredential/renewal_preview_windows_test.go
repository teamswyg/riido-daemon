//go:build riido_windows_renewal

package securecredential

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Microsoft/go-winio"
	"github.com/teamswyg/riido-daemon/internal/userauth"
	"golang.org/x/sys/windows"
)

func previewGrant() userauth.Renewal {
	const host = "https://monolith.api.riido.io"
	return userauth.Renewal{Version: 1, SessionID: "synthetic-login", Resource: host, Token: "synthetic-grant", Scope: "read", Binding: &userauth.CredentialBinding{ClientID: "riido-cli", AccountID: "fixture", KeyFingerprint: strings.Repeat("a", 64), Resource: host, AuthOrigin: "browser"}}
}

func TestWindowsRenewalSchema(t *testing.T) {
	if !userauth.RollingClient() {
		t.Fatal("missing validation tag")
	}
	item := previewGrant()
	raw, err := json.Marshal(item)
	if err != nil || !validWindowsRenewal(raw) || validCachedAccess(raw) {
		t.Fatal("record types overlap")
	}
	for _, scope := range userauth.EverydayWriteScopes() {
		item.Scope = scope
		item.Pending = base64.RawURLEncoding.EncodeToString(make([]byte, 32))
		b, e := json.Marshal(item)
		if e != nil || !validWindowsRenewal(b) {
			t.Error("missing routine grant", scope)
		}
	}
	for _, mutate := range []func(*userauth.Renewal){
		func(r *userauth.Renewal) { r.Scope = "delete:permanent" },
		func(r *userauth.Renewal) { r.Binding = nil },
		func(r *userauth.Renewal) { r.Binding.Resource = "https://monolith.riido.io" },
		func(r *userauth.Renewal) { r.Binding.AuthOrigin = "wrong" },
		func(r *userauth.Renewal) { r.Pending = "bad" },
		func(r *userauth.Renewal) { r.Token = strings.Repeat("x", 513) },
	} {
		bad := previewGrant()
		mutate(&bad)
		if b, e := json.Marshal(bad); e != nil || validWindowsRenewal(b) {
			t.Fatal("accepted invalid record")
		}
	}
	for _, prefix := range []string{`{"token":"other",`, `{"refresh_token":"other",`, `{"sid":"other",`} {
		if validWindowsRenewal(append([]byte(prefix), raw[1:]...)) {
			t.Fatal("unrecognized or duplicate field")
		}
	}
	for _, wire := range [][]byte{nil, {0, 0, 0, 0}, {0, 1, 0, 1}, {0, 0, 0, 2, 1}} {
		if _, e := readRenewalFrame(bytes.NewReader(wire)); e == nil {
			t.Fatal("invalid frame")
		}
	}
}

func TestWindowsRenewalIsolation(t *testing.T) {
	key := sha256.Sum256([]byte(rand.Text()))
	req := request{Version: 1, Key: hex.EncodeToString(key[:]), Operation: "session-save"}
	item := previewGrant()
	raw, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	req.Value = base64.StdEncoding.EncodeToString(raw)
	owner := "test-" + rand.Text()
	slot := renewalSlot(owner, req.Key)
	t.Cleanup(func() {
		if setRegistryBinary(slot, nil) != nil {
			t.Error("test cleanup")
		}
	})
	run := func(sid string, r request) (any, error) {
		input, e := json.Marshal(r)
		if e != nil {
			t.Fatal(e)
		}
		return renewalRecord(sid, input)
	}
	if _, e := run(owner, req); e != nil {
		t.Fatal(e)
	}
	blob, e := readWindowsSlot(slot)
	if e != nil || bytes.Contains(blob, []byte(item.Token)) {
		t.Fatal("unsealed item")
	}
	if _, e = protectAccessItem("access-"+req.Key, blob, true); e == nil {
		t.Fatal("wrong namespace decrypted item")
	}
	req.Operation, req.Value = "session-load", ""
	if _, e = run(owner+"2", req); !errors.Is(e, ErrNotFound) {
		t.Fatal("other user")
	}
	other := req
	other.Key = strings.Repeat("f", 64)
	if _, e = run(owner, other); !errors.Is(e, ErrNotFound) {
		t.Fatal("other grant")
	}
	if _, e = run(owner, req); e != nil {
		t.Fatal(e)
	}
	other = req
	other.Operation = "load"
	if _, e = run(owner, other); !errors.Is(e, ErrUnavailable) {
		t.Fatal("primary credential reachable")
	}
	req.Operation = "session-delete"
	if _, e = run(owner, req); e != nil {
		t.Fatal(e)
	}
	req.Operation = "session-load"
	if _, e = run(owner, req); !errors.Is(e, ErrNotFound) {
		t.Fatal("deleted record still readable")
	}
}

// A real user-mode pipe and synthetic records. No service or user credential
// is created. The ordinary test executable must fail both peer checks.
func TestWindowsRenewalPipe(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid := user.User.Sid.String()
	endpoint := renewalEndpoint + "-test-" + rand.Text()
	listener, err := renewalListener(endpoint, sid)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, e := listener.Accept()
		if e != nil {
			return
		}
		serveRenewalPeer(c, sid)
		c, e = listener.Accept()
		if e != nil {
			return
		}
		defer func() { _ = c.Close() }()
		handleRenewal(c, "test-"+rand.Text())
	}()
	for i := range 2 {
		c, e := winio.DialPipeAccess(t.Context(), endpoint, windows.GENERIC_READ|windows.FILE_WRITE_DATA)
		if e != nil {
			t.Fatal(e)
		}
		if serviceOwnsPipe(c) {
			t.Fatal("test pipe accepted as service")
		}
		req := request{Version: 1, Operation: "session-load", Key: strings.Repeat("5", 64)}
		_, e = exchangeRenewal(c, req)
		_ = c.Close()
		if i == 0 && !errors.Is(e, ErrUnavailable) || i == 1 && !errors.Is(e, ErrNotFound) {
			t.Fatalf("exchange %d: %v", i, e)
		}
	}
	<-done
}
