package standalonecli

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestWindowsProtectedLoginReplacement(t *testing.T) {
	for _, scenario := range []string{"first", "replace", "shared-token", "cancel-read", "cancel-write", "wrong-origin", "revoke-failed"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			store, native, old, link := newProtectedFixture(t)
			pending, err := store.BeginPendingLink(ctx, link)
			if err != nil {
				t.Fatal(err)
			}
			counter := &countedRotationNative{accessNativeFixture: &accessNativeFixture{protectedNativeFixture: native}}
			store.Native = counter
			next := old
			next.AccessToken = "replacement-access"
			next.RefreshToken = "replacement-refresh"
			next.Binding = &userauth.CredentialBinding{AccountID: "replacement-user", Resource: store.Resource, ClientID: "riido-cli", AuthOrigin: userauth.AuthOriginBrowser, KeyFingerprint: strings.Repeat("a", 64)}
			wantSaves, wantRevocations := 1, 1
			switch scenario {
			case "first":
				native.raw = nil
				wantRevocations = 0
			case "shared-token":
				next.RefreshToken = old.RefreshToken
				wantRevocations = 0
			case "cancel-read":
				native.loadErr = securecredential.ErrCancelled
				wantSaves, wantRevocations = 0, 0
			case "cancel-write":
				counter.cancelWrite = 1
				wantRevocations = 0
			case "wrong-origin":
				next.Binding.AuthOrigin = userauth.AuthOriginDesktop
				wantSaves, wantRevocations = 0, 0
			}
			revocations := 0
			manager := protectedManager(t, store, func(req *http.Request) (*http.Response, error) {
				revocations++
				saved, e := decodeProtectedSession(native.raw)
				if e != nil || saved.Credential.AccessToken != next.AccessToken || saved.PendingLink != nil || req.URL.Path != "/oauth/revoke" || req.ParseForm() != nil || req.Form.Get("token") != old.RefreshToken {
					t.Fatal("previous grant revoked before replacement or wrong token")
				}
				response := protectedResponse(req, "{}")
				if scenario == "revoke-failed" {
					response.StatusCode = http.StatusServiceUnavailable
				}
				return response, nil
			})
			err = manager.Login(ctx, next)
			if counter.reads != 1 || counter.writes != wantSaves || revocations != wantRevocations {
				t.Fatalf("protected reads=%d saves=%d revocations=%d", counter.reads, counter.writes, revocations)
			}
			saved, e := decodeProtectedSession(native.raw)
			if e != nil {
				t.Fatal(e)
			}
			switch scenario {
			case "cancel-read", "cancel-write", "wrong-origin":
				if err == nil || (scenario != "wrong-origin" && !errors.Is(err, userauth.ErrConfirmationCancelled)) {
					t.Fatal("unexpected replacement error", err)
				}
				if saved.Credential.SessionID != old.SessionID || saved.Credential.RefreshToken != old.RefreshToken ||
					saved.PendingLink == nil || *saved.PendingLink != pending {
					t.Fatal("failed replacement changed existing login or device link", err)
				}
				return
			case "revoke-failed":
				if !errors.Is(err, userauth.ErrPreviousGrantRevocationFailed) {
					t.Fatal("lost partial failure", err)
				}
			default:
				if err != nil {
					t.Fatal(err)
				}
			}
			if saved.PendingLink != nil || saved.Credential.SessionID == "" || saved.Credential.SessionID == old.SessionID || !userauth.SameCredentialBinding(saved.Credential.Binding, next.Binding) {
				t.Fatal("login replacement inherited the old identity or device link")
			}
			token, err := manager.AccessToken(ctx)
			if err != nil || token != next.AccessToken || counter.reads != 1 || counter.writes != 1 || revocations != wantRevocations {
				t.Fatal("warm read repeated protected operations", err)
			}
		})
	}
}
