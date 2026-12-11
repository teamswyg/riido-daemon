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
	parent := "project-b"
	q := ProjectChange{WorkspaceID: "ws", ExpectedUserID: "actor", ParentGrantID: "parent", Key: "create-1", Kind: "milestone", Action: "CREATE", Title: "목표", ProjectID: &parent}
	grant := Credential{Scope: WorkManageScope, TokenType: "Bearer", AccessToken: "approved"}
	if _, err := client.ChangeProject(t.Context(), grant, q); err == nil || calls != 0 {
		t.Fatal("accepted work management grant")
	}
	grant.Scope = ProjectManageScope
	if got, err := client.ChangeProject(t.Context(), grant, q); err != nil || got != "new-goal" || calls != 1 {
		t.Fatal(got, err, calls)
	}
}
