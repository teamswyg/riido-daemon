package standalonecli

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestResumeLoginRequiresLiveMatchingAccount(t *testing.T) {
	for _, tc := range []struct {
		name            string
		wantErr, reused bool
		calls           int
	}{
		{"match", false, true, 1},
		{"account changed", true, false, 1},
		{"temporary failure", true, false, 1},
		{"origin changed", true, false, 0},
		{"legacy", false, false, 0},
		{"logged out", false, false, 0},
		{"canceled", true, false, 0},
		{"session changed", true, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &testStore{present: tc.name != "logged out"}
			calls := 0
			service, opened := testLoginService(t, store, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Path != "/graphql" {
					t.Errorf("unexpected request %s", r.URL.Path)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if tc.name == "temporary failure" {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				if tc.name == "session changed" {
					store.credential.SessionID = "replacement"
				}
				id := "fixture-user"
				if tc.name == "account changed" {
					id = "different"
				}
				fmt.Fprintf(w, `{"data":{"getMyAccountInfo":{"id":%q}}}`, id)
			})
			binding := &userauth.CredentialBinding{Resource: service.origin, ClientID: "riido-cli", AccountID: "fixture-user", AuthOrigin: userauth.AuthOriginBrowser, KeyFingerprint: testInstallationKey().KeyFingerprint}
			if tc.name == "origin changed" {
				binding.AuthOrigin = userauth.AuthOriginDesktop
			}
			if tc.name == "legacy" {
				binding = nil
			}
			store.credential = userauth.Credential{AccessToken: "local-fixture", TokenType: "Bearer", Scope: "read", ExpiresAt: time.Now().Add(time.Hour), SessionID: "same-session", Binding: binding}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.name == "canceled" {
				cancel()
			}
			result, err := service.ResumeBrowserLogin(ctx)
			if (err != nil) != tc.wantErr || result.Reused != tc.reused || result.Authenticated != tc.reused || calls != tc.calls || *opened != 0 || store.confirms != 0 || store.saves != 0 {
				t.Fatalf("err=%v reused=%v calls=%d browser=%d saves=%d", err, result.Reused, calls, *opened, store.saves)
			}
		})
	}
}
