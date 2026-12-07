package standalonecli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type taskChangeStore struct {
	*testStore
	write *testStore
	scope string
}

func (s *taskChangeStore) workspaceWriteStore(workspace, parent, scope string) (userauth.CredentialStore, error) {
	want := s.scope
	if want == "" {
		want = userauth.WorkWriteScope
	}
	if workspace != "workspace-one" || parent != "parent-login" || scope != want {
		return nil, fmt.Errorf("unexpected approval slot")
	}
	return s.write, nil
}

func TestChangeWorkUsesTheReadRevisionAndExistingWorkspaceApproval(t *testing.T) {
	const version = "2026-12-03T10:11:12.123456Z"
	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"cliGrantId":"parent-login"}`))
	read := userauth.Credential{TokenType: "Bearer", SessionID: "read-fixture", AccessToken: "fixture." + claims + ".fixture", RefreshToken: "read-fixture", ExpiresAt: time.Now().Add(time.Hour)}
	write := userauth.Credential{TokenType: "Bearer", SessionID: "write-fixture", AccessToken: "write-fixture", RefreshToken: "refresh-fixture", Scope: userauth.WorkWriteScope, ExpiresAt: read.ExpiresAt}
	store := &taskChangeStore{testStore: &testStore{present: true, credential: read}, write: &testStore{present: true, credential: write}}
	var saves []userauth.WorkChange
	const bodyVersion = "123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0"
	var bodyReads int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/teams/team-one/documents/component/task-one/body" && r.Method == http.MethodGet && r.Header.Get("Authorization") == "Bearer "+read.AccessToken {
			bodyReads++
			fmt.Fprintf(w, `{"success":true,"resource_id":"task-one","team_id":"team-one","resource_type":"component","revision":%q}`, bodyVersion)
			return
		}
		var req struct {
			Query     string
			Variables struct{ Input userauth.WorkChange }
		}
		if r.URL.Path != "/graphql" || json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("invalid test request")
			return
		}
		switch {
		case strings.Contains(req.Query, "getMyAccountInfo"):
			if r.Header.Get("Authorization") != "Bearer "+read.AccessToken {
				t.Error("identity credential")
			}
			fmt.Fprint(w, `{"data":{"getMyAccountInfo":{"id":"user-one"}}}`)
		case strings.Contains(req.Query, "resolveCLIWorkReference"):
			if !strings.Contains(req.Query, "updatedAt") || r.Header.Get("Authorization") != "Bearer "+read.AccessToken {
				t.Error("revision lookup")
			}
			fmt.Fprintf(w, `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","teamId":"team-one","id":"task-one","key":"RD-22","keyNumber":"22","componentType":"task","updatedAt":%q}}}`, version)
		case strings.Contains(req.Query, "applyCLIWorkChange"):
			if r.Header.Get("Authorization") != "Bearer "+write.AccessToken {
				t.Error("write credential")
			}
			saves = append(saves, req.Variables.Input)
			fmt.Fprint(w, `{"data":{"applyCLIWorkChange":"task-one"}}`)
		default:
			t.Error("unexpected query")
		}
	}))
	defer server.Close()
	service, err := New(Config{APIOrigin: server.URL, Store: store, HTTPClient: server.Client(), OpenBrowser: func(context.Context, string) error { return fmt.Errorf("unexpected browser prompt") }})
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"START", "DONE"} {
		id, err := service.ChangeWork(t.Context(), action, "RD-22", "workspace-one", "team-one", action, userauth.WorkFields{})
		if err != nil || id != "task-one" {
			t.Fatalf("%s: %q %v", action, id, err)
		}
	}
	if len(saves) != 2 {
		t.Fatalf("saved %d requests", len(saves))
	}
	for _, save := range saves {
		if save.Action != save.Key || save.ComponentID != "task-one" || save.ExpectedUpdatedAt != version || save.ExpectedUserID != "user-one" || save.ParentGrantID != "parent-login" || save.WorkspaceID != "workspace-one" || save.TeamID != "team-one" {
			t.Fatal("wrong target, revision, or binding")
		}
	}
	store.scope = userauth.WorkManageScope
	store.write.credential.Scope = store.scope
	markdown := "**검토**"
	if _, err := service.ChangeWork(t.Context(), "UPDATE", "RD-22", "workspace-one", "team-one", "body-once", userauth.WorkFields{Description: &markdown}); err != nil {
		t.Fatal(err)
	}
	if bodyReads != 1 || len(saves) != 3 || saves[2].ExpectedBodyRevision != bodyVersion || saves[2].Scope() != userauth.WorkManageScope || saves[2].Description == nil || *saves[2].Description != markdown {
		t.Fatal("missing body revision or approval binding")
	}
}
