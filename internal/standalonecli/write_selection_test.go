package standalonecli

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type workspaceTestStore struct {
	*testStore
	slots  map[[3]string]*testStore
	offers map[[2]string]bool
}

func (s *workspaceTestStore) beginWorkspaceOffer(_ context.Context, workspace, parent string) (workspaceOffer, error) {
	if s.offers == nil {
		s.offers = map[[2]string]bool{}
	}
	key := [2]string{workspace, parent}
	return workspaceOffer{seen: s.offers[key], remember: func() { s.offers[key] = true }, release: func() {}}, nil
}

func (s *workspaceTestStore) workspaceWriteStore(workspace, parent, scope string) (userauth.CredentialStore, error) {
	key := [3]string{workspace, parent, scope}
	if s.slots[key] == nil {
		s.slots[key] = &testStore{}
	}
	return s.slots[key], nil
}

func TestEverydayWriteApprovalCount(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		first int
	}{{"all", 1}, {"partial", 2}, {"legacy", 19}, {"upgrade", 1}, {"onlyRequired", 19}} {
		t.Run(scenario.name, func(t *testing.T) {
			store := &workspaceTestStore{testStore: &testStore{}, slots: map[[3]string]*testStore{}}
			var required string
			var offers []string
			grant := func(scope string) map[string]any {
				return map[string]any{"scope": scope, "access_token": "test-access-" + scope, "refresh_token": "test-refresh-" + scope, "token_type": "Bearer", "expires_in": 3600, "auth_origin": "browser"}
			}
			service, opened := testLoginService(t, store.testStore, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/oauth/token" {
					t.Errorf("unexpected endpoint %s", r.URL.Path)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				result := grant(required)
				if scenario.name != "legacy" && scenario.name != "onlyRequired" {
					var extras []map[string]any
					for scope := range strings.FieldsSeq(offers[len(offers)-1]) {
						if scenario.name == "partial" && scope == "comment:write" {
							continue
						}
						extras = append(extras, grant(scope))
					}
					if len(extras) > 0 {
						result["additional_grants"] = extras
					}
				}
				_ = json.NewEncoder(w).Encode(result)
			})
			service.store = store
			service.httpClient = &http.Client{Transport: protectedRoundTripper(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/oauth/cli/installation-intents" {
					offers = append(offers, r.Header.Get("X-Riido-Workspace-Scopes"))
				}
				return http.DefaultTransport.RoundTrip(r)
			})}
			run := func(workspace, parent, scope string) {
				t.Helper()
				required = scope
				submitted := false
				err := service.withWriteApproval(context.Background(), scope, workspace, parent, func(_ *userauth.Client, g userauth.Credential) error {
					if g.Scope != scope || g.AccessToken != "test-access-"+scope || g.RefreshToken != "" {
						t.Fatal("unexpected submit grant")
					}
					submitted = true
					return nil
				})
				if err != nil || !submitted {
					t.Fatalf("%s not submitted: %v", scope, err)
				}
			}
			if scenario.name == "upgrade" {
				for _, k := range append(userauth.EverydayWriteScopes()[:5:5], "work:hierarchy") {
					store.slots[[3]string{"workspace-one", "login-one", k}] = &testStore{present: true, credential: userauth.Credential{SessionID: "original", TokenType: "Bearer", Scope: k, AccessToken: "test-access-" + k, RefreshToken: "old", ExpiresAt: time.Now().Add(time.Hour)}}
				}
				run("workspace-one", "login-one", "work:write")
				if *opened != 0 || store.signs != 0 {
					t.Fatal("upgrade prompted on a valid permission")
				}
			}
			for round := 1; round <= 2; round++ {
				// Exercise every permission twice, including follow-up execution and replies.
				for _, scope := range append(userauth.EverydayWriteScopes(), "work:write", "agent:execute", "comment:write") {
					run("workspace-one", "login-one", scope)
				}
				if *opened != scenario.first || len(offers) != scenario.first || store.signs != scenario.first {
					t.Fatalf("round %d: openings %d, offers %v", round, *opened, offers)
				}
				t.Logf("after round %d: %d total browser approvals", round, *opened)
			}
			if scenario.name == "upgrade" {
				prior := store.slots[[3]string{"workspace-one", "login-one", "work:write"}]
				if prior.saves != 0 || prior.credential.SessionID != "original" || len(strings.Fields(offers[0])) != 12 || slices.Contains(strings.Fields(offers[0]), "work:hierarchy") {
					t.Fatal("changed prior approval or included an existing permission", offers)
				}
			} else if offers[0] != "work:manage work:dates comment:write reaction:write planning:manage work:hierarchy work:relations work:materials document:manage comment:manage project:manage meeting:edit meeting:organize meeting:schedule meeting:trash notification:manage agent:execute session:write" || (scenario.name == "partial" && offers[1] != "") {
				t.Fatalf("wrong optional set: %v", offers)
			}
			for _, offer := range offers[1:] {
				if offer != "" {
					t.Fatal("reselected a declined option")
				}
			}
			run("workspace-two", "login-one", "work:write")
			run("workspace-one", "login-two", "work:write")
			if *opened != scenario.first+2 {
				t.Fatal("reused a different login or workspace")
			}
		})
	}
}

func TestConcurrentWriteSelectionPreservesExistingGrant(t *testing.T) {
	ctx := context.Background()
	store := &workspaceTestStore{testStore: &testStore{}, slots: map[[3]string]*testStore{}}
	c := userauth.Credential{Scope: "work:manage", AccessToken: "first"}
	if saved, err := saveAdditional(ctx, store, "workspace", "login", c); err != nil || !saved {
		t.Fatal("first save")
	}
	c.AccessToken = "second"
	if saved, err := saveAdditional(ctx, store, "workspace", "login", c); err != nil || saved {
		t.Fatal("replaced current grant")
	}
	if store.slots[[3]string{"workspace", "login", c.Scope}].credential.AccessToken != "first" {
		t.Fatal("current grant lost")
	}
}
