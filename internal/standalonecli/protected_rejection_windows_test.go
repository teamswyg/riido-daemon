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
