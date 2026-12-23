package standalonecli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userapi"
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
	var moved userauth.ProjectChange
	var relation userauth.WorkRelationChange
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
			Variables struct {
				Input     json.RawMessage
				Kind      string
				Page      int
				Reference string
				TeamID    string
			}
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
			if req.Variables.Reference == "task-one" {
				if !strings.Contains(req.Query, "isTemplate") {
					fmt.Fprint(w, `{"data":{"resolveCLIWorkReference":null}}`)
					return
				}
				fmt.Fprintf(w, `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","teamId":"team-one","id":"task-one","key":null,"keyNumber":null,"componentType":"task","updatedAt":%q,"isTemplate":true}}}`, version)
				return
			}
			if req.Variables.Reference == "RD-24" && req.Variables.TeamID == "team-two" {
				fmt.Fprintf(w, `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","teamId":"team-two","id":"task-two","key":"RD-24","keyNumber":"24","componentType":"task","updatedAt":%q}}}`, version)
				return
			}
			if req.Variables.Reference == "RD-23" {
				fmt.Fprint(w, `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","teamId":"team-one","id":"parent-one","key":"RD-23","keyNumber":"23","componentType":"subtask"}}}`)
				return
			}
			if !strings.Contains(req.Query, "updatedAt") || r.Header.Get("Authorization") != "Bearer "+read.AccessToken {
				t.Error("revision lookup")
			}
			fmt.Fprintf(w, `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","teamId":"team-one","id":"task-one","key":"RD-22","keyNumber":"22","componentType":"task","updatedAt":%q}}}`, version)
		case strings.Contains(req.Query, "getCLIWorkOptions"):
			if r.Header.Get("Authorization") != "Bearer "+read.AccessToken || req.Variables.TeamID != "team-one" {
				t.Error("unscoped option lookup")
			}
			items := []userapi.WorkOption{{ID: "label-second", Name: "버그"}}
			var next *int
			if req.Variables.Kind == "members" {
				if req.Variables.Page == 1 {
					items = make([]userapi.WorkOption, 100)
					for i := range items {
						items[i] = userapi.WorkOption{ID: fmt.Sprintf("member-%d", i), Name: fmt.Sprintf("Person %d", i)}
					}
					items[0].Name = "김유래"
					second := 2
					next = &second
				} else {
					items = []userapi.WorkOption{{ID: "member-later", Name: "김유래"}, {ID: "member-unique", Name: "다른 팀원"}}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"getCLIWorkOptions": map[string]any{"workspaceId": "workspace-one", "teamId": "team-one", "kind": req.Variables.Kind, "page": req.Variables.Page, "nextPage": next, "items": items}}})
		case strings.Contains(req.Query, "applyCLIProjectChange"):
			if r.Header.Get("Authorization") != "Bearer "+write.AccessToken || json.Unmarshal(req.Variables.Input, &moved) != nil {
				t.Error("unexpected move request")
			}
			if moved.ComponentID == nil {
				t.Error("missing project change target")
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"applyCLIProjectChange": *moved.ComponentID}})
		case strings.Contains(req.Query, "applyCLIWorkRelation"):
			if r.Header.Get("Authorization") != "Bearer "+write.AccessToken || json.Unmarshal(req.Variables.Input, &relation) != nil {
				t.Fatal("invalid relation request")
			}
			fmt.Fprint(w, `{"data":{"applyCLIWorkRelation":"task-one"}}`)
		case strings.Contains(req.Query, "applyCLIWorkChange"):
			if r.Header.Get("Authorization") != "Bearer "+write.AccessToken {
				t.Error("write credential")
			}
			var save userauth.WorkChange
			if json.Unmarshal(req.Variables.Input, &save) != nil {
				t.Fatal("invalid work change")
			}
			saves = append(saves, save)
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
	target, none := userapi.WorkReferenceRequest{Reference: "RD-22"}, userapi.WorkReferenceRequest{}
	for _, action := range []string{"START", "DONE"} {
		id, err := service.ChangeWork(t.Context(), action, "workspace-one", "team-one", action, target, none, userauth.WorkFields{})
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
	if _, err := service.ChangeWork(t.Context(), "UPDATE", "workspace-one", "team-one", "body-once", target, none, userauth.WorkFields{Description: &markdown, ExpectedBodyRevision: bodyVersion}); err != nil {
		t.Fatal(err)
	}
	if bodyReads != 0 || len(saves) != 3 || saves[2].ExpectedBodyRevision != bodyVersion || saves[2].Scope() != userauth.WorkManageScope || saves[2].Description == nil || *saves[2].Description != markdown {
		t.Fatal("missing body revision or approval binding")
	}
	store.scope = userauth.WorkHierarchyScope
	store.write.credential.Scope = store.scope
	parent := userapi.WorkReferenceRequest{Reference: "RD-23"}
	if _, err := service.ChangeWork(t.Context(), "UPDATE", "workspace-one", "team-one", "move", target, parent, userauth.WorkFields{}); err != nil {
		t.Fatal(err)
	}
	if len(saves) != 4 || saves[3].ParentTaskID == nil || *saves[3].ParentTaskID != "parent-one" || saves[3].ComponentID != "task-one" || saves[3].ExpectedUpdatedAt != version {
		t.Fatal("missing canonical parent or target revision")
	}
	store.scope = userauth.WorkManageScope
	store.write.credential.Scope = store.scope
	editSelection := func(member, label string) error {
		_, err := service.ChangeWork(t.Context(), "UPDATE", "workspace-one", "team-one", "select", target, userapi.WorkReferenceRequest{}, userauth.WorkFields{AddMember: &member, RemoveLabel: &label})
		return err
	}
	for _, member := range []string{"김유래", "unknown", "id:unavailable"} {
		var choice *WorkOptionError
		if err := editSelection(member, "버그"); !errors.As(err, &choice) || choice.Kind != "members" || len(saves) != 4 {
			t.Fatalf("selection error %v; saves %d", err, len(saves))
		}
	}
	for _, input := range []struct{ name, id string }{{"id:member-later", "member-later"}, {"다른 팀원", "member-unique"}} {
		if err := editSelection(input.name, "버그"); err != nil {
			t.Fatal(err)
		}
		saved := saves[len(saves)-1]
		if saved.Scope() != userauth.WorkManageScope || saved.ExpectedUpdatedAt != version || saved.AddMember == nil || *saved.AddMember != input.id || saved.RemoveLabel == nil || *saved.RemoveLabel != "label-second" || saved.MemberIDs != nil || saved.LabelIDs != nil {
			t.Fatal("unexpected resolved selection")
		}
	}
	store.scope = userauth.WorkRelationsScope
	store.write.credential.Scope = store.scope
	input := userauth.WorkRelationChange{WorkspaceID: "workspace-one", TeamID: "team-one", TargetTeamID: "team-two", Action: "ADD", Category: "blocking", Key: "create-relation"}
	if _, err := service.ChangeWorkRelation(t.Context(), input, target, userapi.WorkReferenceRequest{Reference: "RD-24"}); err != nil {
		t.Fatal(err)
	}
	if relation.SourceID != "task-one" || relation.TargetID != "task-two" || relation.SourceUpdatedAt != version || relation.TargetUpdatedAt != version || relation.ExpectedUserID != "user-one" || relation.ParentGrantID != "parent-login" || relation.TargetTeamID != "team-two" {
		t.Fatal("incorrect relation endpoints, revisions or consent")
	}
	store.scope = userauth.ProjectManageScope
	store.write.credential.Scope = store.scope
	dest := "goal-one"
	move := userauth.ProjectMove{TeamID: "team-one", Destination: "milestone", DestinationID: &dest}
	if got, err := service.MoveWork(t.Context(), "workspace-one", "move-key", target, move); err != nil || got != "task-one" {
		t.Fatal(got, err)
	}
	if moved.Action != "MOVE" || moved.Move == nil || moved.Move.TeamID != "team-one" || moved.Move.DestinationID == nil || *moved.Move.DestinationID != dest || moved.ComponentID == nil || *moved.ComponentID != "task-one" || moved.Key != "move-key" || moved.ExpectedUpdatedAt != version || moved.ExpectedUserID != "user-one" || moved.ParentGrantID != "parent-login" {
		t.Fatalf("incomplete resolved move: %+v", moved)
	}
	projectID := "project-one"
	bodyEdit := userauth.ProjectChange{Action: "UPDATE", Kind: "project", WorkspaceID: "workspace-one", Key: "project-body", ComponentID: &projectID, ExpectedUpdatedAt: version, Description: &markdown, ExpectedBodyRevision: bodyVersion}
	moved = userauth.ProjectChange{}
	if got, err := service.ChangeProject(t.Context(), bodyEdit); err != nil || got != projectID || moved.Description == nil || *moved.Description != markdown || moved.ExpectedBodyRevision != bodyVersion || moved.ParentGrantID != "parent-login" {
		t.Fatalf("project editor update: %q %v %+v", got, err, moved)
	}

	template := userapi.WorkReferenceRequest{Reference: "task-one"}
	for _, action := range []string{"UPDATE", "ARCHIVE", "RESTORE", "TRASH", "START", "DONE"} {
		before := len(saves)
		fields := userauth.WorkFields{}
		store.scope = userauth.WorkManageScope
		switch action {
		case "UPDATE":
			text := "template title"
			fields.Title = &text
			store.scope = userauth.WorkWriteScope
		case "START", "DONE":
			store.scope = userauth.WorkWriteScope
		}
		store.write.credential.Scope = store.scope
		got, err := service.ChangeWork(t.Context(), action, "workspace-one", "team-one", "template-"+action, template, none, fields)
		if action == "START" || action == "DONE" {
			if err == nil || len(saves) != before {
				t.Errorf("template execution accepted for %s", action)
			}
			continue
		}
		if err != nil || got != "task-one" || len(saves) != before+1 || saves[before].ExpectedUpdatedAt != version || saves[before].Action != action {
			t.Errorf("template %s: got %q, err %v", action, got, err)
		}
	}
}
