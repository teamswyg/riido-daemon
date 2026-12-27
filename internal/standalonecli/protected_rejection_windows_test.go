package standalonecli

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// Simulate a late write/execute rejection with and without the optional DPAPI item.
// Neither the failed operation nor a new browser approval may be started here.
func TestWindowsProtectedWriteRejection(t *testing.T) {
	for _, scope := range []string{userauth.WorkWriteScope, userauth.AgentExecuteScope} {
		for _, scenario := range []string{"missing-cache", "warm", "replacement", "pending", "cancel-save", "cancel-read"} {
			t.Run(scope+"/"+scenario, func(t *testing.T) {
				checkWindowsRejection(t, scope, scenario)
			})
		}
	}
}

func checkWindowsRejection(t *testing.T, scope, scenario string) {
	t.Helper()
	ctx := t.Context()
	store, n, c := newAccessFixture(t)
	c.Scope = scope
	c.ExpiresAt = time.Now().UTC().Add(time.Hour)
	rejected := c
	rejected.RefreshToken = ""
	counter := &countedRotationNative{accessNativeFixture: n}
	store.Native = counter
	service := Service{origin: store.Resource, httpClient: &http.Client{Transport: protectedRoundTripper(func(*http.Request) (*http.Response, error) {
		t.Fatal("rejection attempted a network request")
		return nil, nil
	})}}
	writer, err := service.workspaceWriter(scope)
	if err != nil {
		t.Fatal(err)
	}
	reads, writes := 1, 1
	switch scenario {
	case "warm":
		if err = store.SaveAccess(ctx, c.AccessGrant()); err != nil {
			t.Fatal(err)
		}
		reads, writes = 0, 0
	case "replacement":
		c.SessionID = "new-session"
		writes = 0
	case "pending":
		c.RefreshRecoverySecret = strings.Repeat("A", 43)
	case "cancel-save":
		counter.cancelWrite = 1
	case "cancel-read":
		n.loadErr = securecredential.ErrCancelled
		writes = 0
	}
	before, err := encodeCredential(c)
	if err != nil {
		t.Fatal(err)
	}
	n.raw = bytes.Clone(before)
	err = userauth.NewManager(writer, store).RejectWorkspaceWrite(ctx, rejected)
	t.Logf("protected loads=%d saves=%d", counter.reads, counter.writes)
	if counter.reads != reads || counter.writes != writes || len(n.lock) != 1 {
		t.Fatalf("expected protected loads=%d saves=%d and released slot lock", reads, writes)
	}
	if scenario == "cancel-read" || scenario == "cancel-save" {
		if !errors.Is(err, userauth.ErrConfirmationCancelled) || !bytes.Equal(before, n.raw) {
			t.Fatal("cancellation lost its cause or modified the protected record", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if scenario == "warm" {
		g, e := store.LoadAccess(ctx)
		if e != nil || !g.Rejected || !bytes.Equal(before, n.raw) {
			t.Fatal("cached rejection touched primary or lost marker", e)
		}
		return
	}
	if scenario == "replacement" {
		if !bytes.Equal(before, n.raw) || len(n.access) != 0 {
			t.Fatal("replaced login was modified")
		}
		return
	}
	after, err := decodeProtectedSession(n.raw)
	if err != nil || after.Credential.ExpiresAt.After(time.Now()) {
		t.Fatal("rejected access remained valid", err)
	}
	c.ExpiresAt = after.Credential.ExpiresAt
	if after.Credential != c || scenario == "pending" && len(n.access) != 0 {
		t.Fatal("rejection changed approval or exposed a pending rotation")
	}
}

// A rejected workspace bearer must not become usable again when
// preparation fails, including when the helper loses its response.
func TestWindowsWorkspaceDenialCancel(t *testing.T) {
	for _, scope := range []string{userauth.WorkWriteScope, userauth.AgentExecuteScope} {
		for _, layout := range []string{"legacy", "bound"} {
			for _, failure := range windowsPreparationFailures {
				t.Run(scope+"/"+layout+"/"+failure.name, func(t *testing.T) {
					verifyWindowsWorkspaceDenialCancel(t, scope, layout, failure)
				})
			}
		}
	}
}

func verifyWindowsWorkspaceDenialCancel(t *testing.T, scope, layout string, failure preparationFailure) {
	t.Helper()
	ctx := t.Context()
	store, n, c := newAccessFixture(t)
	c.Scope, c.Binding = scope, nil
	c.SessionID = "workspace-session"
	c.ExpiresAt = time.Now().UTC().Add(time.Hour)
	if layout == "bound" {
		c.Binding = &userauth.CredentialBinding{AccountID: "fixture-user", Resource: store.Resource, ClientID: "riido-cli", AuthOrigin: userauth.AuthOriginBrowser, KeyFingerprint: strings.Repeat("a", 64)}
	}
	if err := saveProtectedCredential(t, store, c); err != nil {
		t.Fatal(err)
	}
	before := bytes.Clone(n.raw)
	counter := &countedRotationNative{accessNativeFixture: n}
	n.saveErr, n.commitOnFail = failure.cause, failure.committed
	var recovery string
	prepWrites := 2
	if failure.committed {
		prepWrites = 1
	}
	store.Native = counter
	requests := 0
	service := Service{origin: store.Resource, httpClient: &http.Client{Transport: protectedRoundTripper(func(req *http.Request) (*http.Response, error) {
		requests++
		if counter.writes != prepWrites || req.URL.Path != "/oauth/token" || req.ParseForm() != nil || req.Form.Get("recovery_secret") == "" || (!failure.committed && len(n.access) != 0) ||
			(failure.committed && req.Form.Get("recovery_secret") != recovery) {
			t.Fatal("unexpected network request or access left during rotation")
		}
		return protectedResponse(req, `{"access_token":"rotated","refresh_token":"rotated-refresh","token_type":"Bearer","expires_in":3600,"refresh_recovery":"v1"}`), nil
	})}}
	writer, err := service.workspaceWriter(scope)
	if err != nil {
		t.Fatal(err)
	}
	rejected := c
	rejected.RefreshToken = ""
	if err = userauth.NewManager(writer, store).RejectWorkspaceWrite(ctx, rejected); err != nil {
		t.Fatal(err)
	}
	access := func() (userauth.Credential, error) {
		return userauth.NewManager(writer, store).WorkspaceWriteAccess(ctx, scope, func() (userauth.Credential, error) {
			t.Fatal("unexpected browser approval")
			return userauth.Credential{}, nil
		})
	}
	if grant, e := access(); !errors.Is(e, failure.want) || grant.AccessToken != "" ||
		requests != 0 || counter.reads != 1 || counter.writes != 1 || bytes.Equal(before, n.raw) == failure.committed {
		t.Fatal("interrupted save repeated or left unexpected protected state", e)
	}
	if failure.committed {
		stored, e := decodeProtectedSession(n.raw)
		if e != nil || stored.Credential.RefreshRecoverySecret == "" || stored.Credential.SessionID != c.SessionID {
			t.Fatal("missing recovery after lost save response")
		}
		recovery = stored.Credential.RefreshRecoverySecret
	}
	n.saveErr, n.commitOnFail = nil, false
	marker, err := store.LoadAccess(ctx)
	if err != nil || !marker.Rejected || marker.SessionID != c.SessionID || marker.AccessToken != c.AccessToken ||
		marker.Scope != scope || !userauth.SameCredentialBinding(marker.Binding, c.Binding) {
		t.Error("missing rejection after interrupted preparation")
	}
	for range 2 {
		grant, e := access()
		if e != nil || grant.AccessToken != "rotated" || grant.RefreshToken != "" || grant.SessionID != c.SessionID ||
			grant.Scope != scope || requests != 1 || counter.reads != 2 || counter.writes != prepWrites+1 {
			t.Fatalf("next command returned stale access or repeated rotation: requests=%d reads=%d saves=%d err=%v", requests, counter.reads, counter.writes, e)
		}
	}
}
