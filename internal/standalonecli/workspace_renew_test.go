package standalonecli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type renewalFixture struct {
	*testStore
	slots  map[[3]string]*renewalCredential
	active bool
	scans  int
}

type renewalCredential struct {
	*testStore
	access userauth.AccessGrant
	loads  int
}

func (s *renewalCredential) Load(ctx context.Context) (userauth.Credential, error) {
	s.loads++
	return s.testStore.Load(ctx)
}

func (s *renewalCredential) Save(ctx context.Context, c userauth.Credential) error {
	s.access = userauth.AccessGrant{}
	if c.RefreshRecoverySecret == "" {
		s.access = c.AccessGrant()
	}
	return s.testStore.Save(ctx, c)
}

func (s *renewalCredential) LoadAccess(context.Context) (userauth.AccessGrant, error) {
	return s.access, nil
}

func (s *renewalCredential) SaveAccess(_ context.Context, v userauth.AccessGrant) error {
	s.access = v
	return nil
}

func (s *renewalFixture) currentRenewalSlots(ctx context.Context) writeSlots {
	if !s.active {
		return nil
	}
	s.scans++
	return s
}

func (s *renewalFixture) workspaceWriteStore(workspace, parent, scope string) (userauth.CredentialStore, error) {
	key := [3]string{workspace, parent, scope}
	if s.slots[key] == nil {
		s.slots[key] = &renewalCredential{testStore: &testStore{}}
	}
	return s.slots[key], nil
}

func (s *renewalFixture) expired(ws, parent, scope string) *renewalCredential {
	v, _ := s.workspaceWriteStore(ws, parent, scope)
	slot := v.(*renewalCredential)
	slot.credential = userauth.Credential{SessionID: "existing-" + scope, Scope: scope, AccessToken: "old-" + scope, TokenType: "Bearer", RefreshToken: "refresh-" + scope, ExpiresAt: time.Now().Add(-time.Minute)}
	slot.present = true
	slot.access = slot.credential.AccessGrant()
	return slot
}

func TestWorkspaceRenewalAfterOneInteractiveWrite(t *testing.T) {
	for _, scenario := range []string{"all", "partial", "noninteractive", "noHelper", "failedWrite", "interrupted", "revoked"} {
		t.Run(scenario, func(t *testing.T) {
			fixture := &renewalFixture{testStore: &testStore{}, active: scenario != "noHelper", slots: map[[3]string]*renewalCredential{}}
			scopes := userauth.EverydayWriteScopes()
			for _, scope := range scopes {
				fixture.expired("ws", "parent", scope)
			}
			other := fixture.expired("other", "parent", scopes[1])
			previous := fixture.expired("ws", "previous", scopes[1])
			slot := func(i int) *renewalCredential { return fixture.slots[[3]string{"ws", "parent", scopes[i]}] }
			want := len(scopes)
			switch scenario {
			case "partial":
				delete(fixture.slots, [3]string{"ws", "parent", scopes[1]})
				slot(2).access.Rejected = true
				slot(3).access.ExpiresAt = time.Now().Add(time.Hour)
				slot(4).access.SessionID = "replaced"
				slot(5).access.Scope = scopes[0]
				slot(6).credential.RefreshRecoverySecret = "pending"
				want -= 6
			case "noninteractive", "noHelper", "failedWrite":
				want = 1
			case "interrupted":
				want = 2
			}
			var requests atomic.Int32
			service, opened := testLoginService(t, fixture.testStore, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/oauth/token" || r.ParseForm() != nil || r.Form.Get("recovery_secret") == "" {
					t.Error("unexpected authorization or non-recoverable refresh")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				n := requests.Add(1)
				scope := strings.TrimPrefix(r.Form.Get("refresh_token"), "refresh-")
				if n == 2 && scenario == "interrupted" {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				if n == 2 && scenario == "revoked" {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"scope": scope, "access_token": "new-" + scope, "refresh_token": "next-" + scope, "token_type": "Bearer", "expires_in": 86400, "refresh_recovery": "v1"})
			})
			service.store = fixture
			if scenario == "noninteractive" {
				service.openBrowser = nil
			}
			fail := errors.New("mutation failed")
			submits := 0
			run := func(scope string) error {
				return service.withWriteApproval(t.Context(), scope, "ws", "parent", func(_ *userauth.Client, c userauth.Credential) error {
					submits++
					if c.Scope != scope || c.AccessToken != "new-"+scope || c.RefreshToken != "" {
						t.Fatal("wrong credential")
					}
					if scenario == "failedWrite" {
						return fail
					}
					return nil
				})
			}
			err := run(scopes[0])
			if scenario == "failedWrite" && !errors.Is(err, fail) || scenario != "failedWrite" && err != nil {
				t.Fatal(err)
			}
			if requests.Load() != int32(want) || other.loads+previous.loads != 0 || submits != 1 || *opened != 0 {
				t.Fatalf("rotations=%d want=%d submits=%d browser=%d", requests.Load(), want, submits, *opened)
			}
			switch scenario {
			case "all":
				fixture.active = false
				service.openBrowser = nil
				for range 10 {
					for _, scope := range scopes {
						if err := run(scope); err != nil {
							t.Fatal(err)
						}
					}
				}
				for i := range scopes {
					if slot(i).loads != 1 || slot(i).credential.SessionID != "existing-"+scopes[i] {
						t.Fatal("repeated protected read or lost session", i)
					}
				}
				if submits != 191 || requests.Load() != 19 || *opened != 0 || fixture.scans != 1 {
					t.Fatal("unexpected repeated interaction")
				}
			case "partial":
				if slot(1).present || slot(2).loads+slot(3).loads+slot(5).loads != 0 || slot(4).saves+slot(6).saves != 0 {
					t.Fatal("touched an ineligible credential")
				}
			case "interrupted":
				if slot(1).credential.RefreshRecoverySecret == "" || slot(1).access.AccessToken != "" {
					t.Fatal("lost recovery state")
				}
			case "revoked":
				if slot(1).present || slot(2).credential.AccessToken != "new-"+scopes[2] {
					t.Fatal("revocation did not stay isolated")
				}
			}
		})
	}
}
