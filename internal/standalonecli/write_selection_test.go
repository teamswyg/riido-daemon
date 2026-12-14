package standalonecli

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type workspaceTestStore struct {
	*testStore
	slots map[[3]string]*testStore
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
	}{{"all", 1}, {"partial", 2}, {"legacy", 5}} {
		t.Run(scenario.name, func(t *testing.T) {
			store := &workspaceTestStore{&testStore{}, map[[3]string]*testStore{}}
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
				if scenario.name != "legacy" {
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
					offers = append(offers, r.Header.Get("X-Riido-Optional-Scopes"))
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
			for round := 1; round <= 2; round++ {
				// Create, change status, edit description, set dates, comment, reply, react.
				for _, scope := range []string{"work:write", "work:write", "work:manage", "work:dates", "comment:write", "comment:write", "reaction:write"} {
					run("workspace-one", "login-one", scope)
				}
				if *opened != scenario.first || len(offers) != scenario.first || store.signs != scenario.first {
					t.Fatalf("round %d: openings %d, offers %v", round, *opened, offers)
				}
				t.Logf("after round %d: %d total browser approvals", round, *opened)
			}
			if offers[0] != "work:manage work:dates comment:write reaction:write" || (scenario.name == "partial" && offers[1] != "") {
				t.Fatalf("wrong optional set: %v", offers)
			}
			run("workspace-one", "login-one", "agent:execute")
			if *opened != scenario.first+1 || offers[len(offers)-1] != "" {
				t.Fatal("execution must be separate")
			}
			run("workspace-two", "login-one", "work:write")
			run("workspace-one", "login-two", "work:write")
			if *opened != scenario.first+3 {
				t.Fatal("reused a different login or workspace")
			}
		})
	}
}

func TestConcurrentWriteSelectionPreservesExistingGrant(t *testing.T) {
	ctx := context.Background()
	store := &workspaceTestStore{&testStore{}, map[[3]string]*testStore{}}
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
