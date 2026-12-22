package userauth

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestProjectCreationUsesSeparateWorkspaceApproval(t *testing.T) {
	const origin = "https://monolith.riido.io"
	calls := 0
	client := &Client{config: Config{Resource: origin, Scopes: []string{ProjectManageScope}}, http: &http.Client{Transport: sessionRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		var req struct {
			Query     string
			Variables struct{ Input ProjectChange }
		}
		if r.URL.String() != origin+"/graphql" || r.Header.Get("Authorization") != "Bearer approved" || json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Fatal("unexpected request")
		}
		q := req.Variables.Input
		if !strings.Contains(req.Query, "applyCLIProjectChange") || q.ProjectID == nil || *q.ProjectID != "project-b" || q.Kind != "milestone" || q.ExpectedUserID != "actor" || q.ParentGrantID != "parent" || q.Key != "create-1" {
			t.Fatal(q)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":{"applyCLIProjectChange":"new-goal"}}`)), Header: make(http.Header)}, nil
	})}}
	parent, title := "project-b", "목표"
	q := ProjectChange{WorkspaceID: "ws", ExpectedUserID: "actor", ParentGrantID: "parent", Key: "create-1", Kind: "milestone", Action: "CREATE", Title: &title, ProjectID: &parent}
	grant := Credential{Scope: WorkManageScope, TokenType: "Bearer", AccessToken: "approved"}
	if _, err := client.ChangeProject(t.Context(), grant, q); err == nil || calls != 0 {
		t.Fatal("accepted work management grant")
	}
	grant.Scope = ProjectManageScope
	if got, err := client.ChangeProject(t.Context(), grant, q); err != nil || got != "new-goal" || calls != 1 {
		t.Fatal(got, err, calls)
	}
}

func TestProjectEditConfirmsOnlySelectedTarget(t *testing.T) {
	const origin = "https://monolith.riido.io"
	id, title := "project-b", "날짜 확인"
	q := ProjectChange{WorkspaceID: "ws", ExpectedUserID: "actor", ParentGrantID: "parent", Key: "edit-1", Kind: "project", Action: "UPDATE", ComponentID: &id, Title: &title, ExpectedUpdatedAt: "2026-12-12T06:05:04.123456Z", ClearEndDate: true}
	saved := "project-a"
	client := &Client{config: Config{Resource: origin, Scopes: []string{ProjectManageScope}}, http: &http.Client{Transport: sessionRoundTrip(func(r *http.Request) (*http.Response, error) {
		var req struct{ Variables struct{ Input ProjectChange } }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		input := req.Variables.Input
		if input.ComponentID == nil || *input.ComponentID != id || !input.ClearEndDate || input.ExpectedUpdatedAt != q.ExpectedUpdatedAt || input.ProjectID != nil {
			t.Fatal(input)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":{"applyCLIProjectChange":"` + saved + `"}}`)), Header: make(http.Header)}, nil
	})}}
	grant := Credential{Scope: ProjectManageScope, TokenType: "Bearer", AccessToken: "approved"}
	if _, err := client.ChangeProject(t.Context(), grant, q); err == nil {
		t.Fatal("a different project ID cannot confirm the edit")
	}
	saved = id
	if got, err := client.ChangeProject(t.Context(), grant, q); err != nil || got != id {
		t.Fatal(got, err)
	}
}
