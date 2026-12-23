package userapi

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestHierarchySummaryKeepsProviderContract(t *testing.T) {
	q := InspectRequest{Kind: "browse", WorkspaceID: "w", TeamID: "t", ChangeType: "hierarchy", Page: 1, Limit: 20, View: "full"}
	item := map[string]any{"id": "a", "componentType": "task", "workspaceId": "w", "schemaVersion": "v1", "ownerTeamId": "t", "milestones": []any{}, "componentMembers": []any{map[string]any{"workspaceMember": map[string]any{"id": "m", "nickname": "n"}}}, "componentLabels": []any{map[string]any{"label": map[string]any{"id": "l", "labelName": "x"}}}, "document": map[string]any{"HTMLContent": "sensitive", "tiptapDocumentId": "doc"}, "createdBy": "c", "createdByWorkspaceMember": "cm", "lastUpdatedBy": "u", "lastUpdatedByWorkspaceMember": "um"}
	run := func(raw []byte) map[string]any {
		out, err := q.browsePage(raw)
		var x map[string]any
		if err != nil || json.Unmarshal(out, &x) != nil {
			t.Fatalf("page %v", err)
		}
		return x
	}
	raw, _ := json.Marshal(map[string]any{"page": 1, "meta": map[string]any{"total": 7, "nextPage": 2}, "total": 7, "nextPage": 2, "items": []any{item}})
	full := run(raw)
	if !reflect.DeepEqual(full["items"].([]any)[0], item) {
		t.Fatal("full row discarded fields")
	}
	q.View = "compact"
	p := run(raw)
	compact := p["items"].([]any)[0].(map[string]any)
	if compact["document"] != nil || compact["componentMembers"] != nil || compact["assignees"] == nil || compact["labels"] == nil {
		t.Errorf("summary %v", compact)
	}
	expected := map[string]any{"returned": float64(1), "page": float64(1), "limit": float64(20), "total": float64(7), "has_next": true, "complete": false}
	if !reflect.DeepEqual(p["page_info"], expected) {
		t.Errorf("page info %v", p["page_info"])
	}
	q.KnownDigest = p["digest"].(string)
	if same := run(raw); same["unchanged"] != true || same["items"] != nil || same["page_info"] != nil {
		t.Error("digest should suppress result")
	}
}

func TestBrowsePageUnknownVsFinal(t *testing.T) {
	q := InspectRequest{Kind: "browse", WorkspaceID: "w", TeamID: "t", ChangeType: "hierarchy", Page: 2, Limit: 3}
	for _, c := range []struct {
		raw  string
		want any
	}{{`{"page":2,"items":[],"meta":{"total":0}}`, nil}, {`{"page":2,"items":[],"meta":{"nextPage":null,"total":0}}`, true}, {`{"page":2,"items":[],"nextPage":null,"total":0}`, true}} {
		got, e := q.browsePage([]byte(c.raw))
		var x struct {
			Info map[string]any `json:"page_info"`
		}
		if e != nil || json.Unmarshal(got, &x) != nil || x.Info == nil || x.Info["complete"] != c.want || x.Info["returned"] != float64(0) {
			t.Errorf("raw=%s result=%s", c.raw, got)
		}
	}
}

func TestDirectoryCompatibility(t *testing.T) {
	query := strings.Replace(workOptionsQuery, "nextPage items{id name}", "nextPage sourceCount items{id name memberCount activeMemberCount}", 1)
	body := `{"errors":[{"message":"Cannot query field \"memberCount\" on type \"CLIWorkOption\".","extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}]}`
	check := func(raw string, status int) string {
		return previousScopeSelection(&http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(raw))}, query)
	}
	if check(body, 422) != workOptionsQuery || check(body, 403) != "" || check(strings.Replace(body, "memberCount", "newField", 1), 422) != "" || check(strings.Replace(body, `{"errors"`, `{"data":{},"errors"`, 1), 422) != "" {
		t.Fatal("unexpected downgrade")
	}
}
