package standalonecli

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type countedRotationNative struct {
	*accessNativeFixture
	reads, writes, cancelWrite int
}

func (n *countedRotationNative) Load(ctx context.Context) ([]byte, error) {
	n.reads++
	return n.accessNativeFixture.Load(ctx)
}

func (n *countedRotationNative) Save(ctx context.Context, data []byte) error {
	n.writes++
	if n.writes == n.cancelWrite {
		return securecredential.ErrCancelled
	}
	return n.accessNativeFixture.Save(ctx, data)
}

func TestWindowsProtectedRotation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		cancel   int
		requests int
		saves    int
	}{
		{"normal", 0, 1, 2},
		{"prepare-cancelled", 1, 0, 1},
		{"commit-cancelled", 2, 1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, n, old, link := newProtectedFixture(t)
			pending, err := store.BeginPendingLink(t.Context(), link)
			if err != nil {
				t.Fatal(err)
			}
			old.ExpiresAt = time.Now().Add(-time.Hour)
			if err = saveProtectedCredential(t, store, old); err != nil {
				t.Fatal(err)
			}
			counter := &countedRotationNative{accessNativeFixture: &accessNativeFixture{protectedNativeFixture: n}, cancelWrite: tc.cancel}
			store.Native = counter
			calls := 0
			manager := protectedManager(t, store, func(req *http.Request) (*http.Response, error) {
				calls++
				record, e := decodeProtectedSession(n.raw)
				if e != nil || req.URL.Path != "/oauth/token" || req.ParseForm() != nil || record.Credential.RefreshRecoverySecret == "" || req.Form.Get("recovery_secret") != record.Credential.RefreshRecoverySecret || record.PendingLink == nil || *record.PendingLink != pending {
					t.Fatal("refresh sent before recovery and device link were safely saved")
				}
				return protectedResponse(req, `{"access_token":"next","refresh_token":"next-refresh","token_type":"Bearer","expires_in":3600,"refresh_recovery":"v1"}`), nil
			})
			token, err := manager.AccessToken(t.Context())
			if counter.reads != 1 || counter.writes != tc.saves || calls != tc.requests {
				t.Fatalf("protected loads=%d saves=%d requests=%d", counter.reads, counter.writes, calls)
			}
			after, decodeErr := decodeProtectedSession(n.raw)
			if decodeErr != nil || after.Credential.SessionID != old.SessionID || after.PendingLink == nil || *after.PendingLink != pending {
				t.Fatal("login or pending link changed")
			}
			if tc.cancel != 0 {
				if !errors.Is(err, userauth.ErrConfirmationCancelled) || token != "" || len(counter.access) != 0 || after.Credential.AccessToken != old.AccessToken || (after.Credential.RefreshRecoverySecret != "") != (tc.cancel == 2) {
					t.Fatalf("incorrect cancellation state: %v", err)
				}
				return
			}
			if err != nil || token != "next" || after.Credential.RefreshRecoverySecret != "" {
				t.Fatal("refresh failed", err)
			}
			token, err = manager.AccessToken(t.Context())
			if err != nil || token != "next" || counter.reads != 1 || counter.writes != 2 || calls != 1 {
				t.Fatal("warm access repeated protected operations", err)
			}
		})
	}
}

func TestWindowsProtectedRotationIdentity(t *testing.T) {
	store, n, c := newAccessFixture(t)
	c.Binding = &userauth.CredentialBinding{AccountID: "fixture-user", Resource: store.Resource, ClientID: "riido-cli", AuthOrigin: userauth.AuthOriginBrowser, KeyFingerprint: strings.Repeat("a", 64)}
	var err error
	n.raw, err = encodeCredential(c)
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := store.Lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	for name, alter := range map[string]func(*userauth.Credential){
		"scope":   func(v *userauth.Credential) { v.Scope = "work:write" },
		"session": func(v *userauth.Credential) { v.SessionID = "new-login" },
		"account": func(v *userauth.Credential) { v.Binding.AccountID = "changed-account" },
		"origin":  func(v *userauth.Credential) { v.Binding.AuthOrigin = userauth.AuthOriginDesktop },
		"key":     func(v *userauth.Credential) { v.Binding.KeyFingerprint = strings.Repeat("b", 64) },
		"unbound": func(v *userauth.Credential) { v.Binding = nil },
	} {
		v, save, e := store.LoadForRotationLocked(t.Context())
		if e != nil {
			t.Fatal(e)
		}
		alter(&v)
		if !errors.Is(save(t.Context(), v), securecredential.ErrUnavailable) || n.saves != 0 || len(n.events) != 0 {
			t.Fatalf("%s crossed the rotation boundary", name)
		}
	}
}

type preparationFailure struct {
	name        string
	cause, want error
	committed   bool
}

var windowsPreparationFailures = []preparationFailure{
	{"cancel", securecredential.ErrCancelled, userauth.ErrConfirmationCancelled, false},
	{"locked", securecredential.ErrInteractionRequired, userauth.ErrStoreLocked, false},
	{"timeout", context.DeadlineExceeded, context.DeadlineExceeded, false},
	{"lost-save-response", context.DeadlineExceeded, context.DeadlineExceeded, true},
}

func TestWindowsProtectedReadDenialCancel(t *testing.T) {
	for _, failure := range windowsPreparationFailures {
		t.Run(failure.name, func(t *testing.T) { verifyWindowsReadDenial(t, failure) })
	}
}

func verifyWindowsReadDenial(t *testing.T, failure preparationFailure) {
	t.Helper()
	ctx := t.Context()
	store, n, c := newAccessFixture(t)
	c.Binding = &userauth.CredentialBinding{AccountID: "fixture-user", Resource: store.Resource, ClientID: "riido-cli", AuthOrigin: userauth.AuthOriginBrowser, KeyFingerprint: strings.Repeat("a", 64)}
	var err error
	n.raw, err = encodeCredential(c)
	if err != nil {
		t.Fatal(err)
	}
	rejected := c.AccessGrant()
	rejected.Rejected = true
	if err := store.SaveAccess(ctx, rejected); err != nil {
		t.Fatal(err)
	}
	n.saveErr, n.commitOnFail = failure.cause, failure.committed
	counter := &countedRotationNative{accessNativeFixture: n}
	store.Native = counter
	manager := protectedManager(t, store, func(*http.Request) (*http.Response, error) {
		t.Fatal("interrupted preparation sent a request")
		return nil, nil
	})
	if token, err := manager.AccessToken(ctx); token != "" || !errors.Is(err, failure.want) {
		t.Fatal("failed preparation lost its cause", err)
	}
	g, err := store.LoadAccess(ctx)
	if err != nil || !g.Rejected || g.SessionID != c.SessionID || g.AccessToken != c.AccessToken || !userauth.SameCredentialBinding(c.Binding, g.Binding) || counter.reads != 1 || counter.writes != 1 {
		t.Error("interrupted preparation lost the rejected grant or repeated protected access", err)
	}
	if errors.Is(failure.cause, securecredential.ErrCancelled) {
		// Repeating a cancelled attempt still cannot return the old bearer.
		if token, e := manager.AccessToken(ctx); token != "" || !errors.Is(e, userauth.ErrConfirmationCancelled) {
			t.Fatal("next attempt reused the rejected bearer", e)
		}
	}
	beforeRetry := counter.reads
	n.saveErr, n.commitOnFail = nil, false
	calls := 0
	retry := protectedManager(t, store, func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Path != "/oauth/token" || req.ParseForm() != nil || req.Form.Get("recovery_secret") == "" {
			t.Fatal("unexpected refresh request")
		}
		return protectedResponse(req, `{"access_token":"rotated","refresh_token":"rotated-refresh","token_type":"Bearer","expires_in":3600,"refresh_recovery":"v1"}`), nil
	})
	for range 2 {
		if token, e := retry.AccessToken(ctx); e != nil || token != "rotated" || calls != 1 || counter.reads != beforeRetry+1 {
			t.Fatalf("next command reused rejected access or repeated confirmation: calls=%d loads=%d err=%v", calls, counter.reads, e)
		}
	}
}
