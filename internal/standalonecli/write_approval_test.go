package standalonecli

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestWorkspaceWriteRejectionDoesNotReplayOrDiscardConsent(t *testing.T) {
	for _, tc := range []struct {
		name    string
		revoked bool
		outage  bool
	}{
		{name: "renewable"}, {name: "revoked", revoked: true}, {name: "refresh outage", outage: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sends, refreshes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/graphql":
					if sends.Add(1) == 1 {
						w.WriteHeader(http.StatusUnauthorized)
						return
					}
					if r.Header.Get("Authorization") != "Bearer fresh" || tc.revoked {
						t.Error("unapproved replay")
					}
					fmt.Fprint(w, `{"data":{"applyCLIWorkChange":"task-one"}}`)
				case "/oauth/token":
					if refreshes.Add(1) == 1 && tc.outage {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					if r.FormValue("refresh_token") != "original-refresh" || r.FormValue("recovery_secret") == "" {
						t.Error("unsafe refresh")
					}
					if tc.revoked {
						w.WriteHeader(http.StatusBadRequest)
						fmt.Fprint(w, `{"error":"invalid_grant"}`)
						return
					}
					fmt.Fprint(w, `{"access_token":"fresh","refresh_token":"rotated","token_type":"Bearer","expires_in":600,"refresh_recovery":"v1"}`)
				default:
					t.Error("unexpected request")
				}
			}))
			defer server.Close()
			grant := userauth.Credential{SessionID: "workspace-session", AccessToken: "old", RefreshToken: "original-refresh", ExpiresAt: time.Now().Add(time.Hour), TokenType: "Bearer", Scope: userauth.WorkManageScope}
			store := &taskChangeStore{testStore: &testStore{}, write: &testStore{credential: grant, present: true}, scope: grant.Scope}
			svc, err := New(Config{APIOrigin: server.URL, Store: store})
			if err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			send := func() error {
				return svc.withWriteApproval(ctx, grant.Scope, "workspace-one", "parent-login", func(c *userauth.Client, g userauth.Credential) error {
					_, err := c.SubmitWorkChange(ctx, g, userauth.WorkChange{Action: "ARCHIVE", WorkspaceID: "workspace-one", TeamID: "team-one", ComponentID: "task-one", Key: "archive-01"})
					return err
				})
			}
			if err := send(); !errors.Is(err, ErrWriteRefreshRequired) || !store.write.present || sends.Load() != 1 || refreshes.Load() != 0 {
				t.Fatal("write was replayed or consent discarded", err)
			}
			wantRefreshes := int32(1)
			if tc.outage {
				err = send()
				var transient *userauth.Error
				if !errors.As(err, &transient) || !transient.Retryable || !store.write.present || store.write.credential.RefreshRecoverySecret == "" || sends.Load() != 1 {
					t.Fatal("refresh outage discarded approval or replayed the write", err)
				}
				wantRefreshes++
			}
			err = send()
			if tc.revoked {
				if !errors.Is(err, ErrWriteConsentRequired) || store.write.present || sends.Load() != 1 {
					t.Fatal("revocation did not stop next write", err)
				}
			} else if err != nil || sends.Load() != 2 || store.write.credential.RefreshToken != "rotated" {
				t.Fatal("failed to renew on explicit retry", err)
			}
			if refreshes.Load() != wantRefreshes || store.confirms != 0 || store.write.confirms != 0 {
				t.Fatal("unexpected refresh or consent attempt")
			}
		})
	}
}
