package userapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestTaskTemplateSettingsRead(t *testing.T) {
	var w Work
	if err := json.Unmarshal([]byte(`{"isTemplate":true,"dueOffsetDays":0,"templateParticipantPreset":null,"templateParticipantIds":[]}`), &w); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(w)
	for _, key := range []string{"dueOffsetDays", "templateParticipantPreset", "templateParticipantIds"} {
		if !strings.Contains(workQuery, key) || !strings.Contains(workV2Query, key) || !strings.Contains(string(b), key) {
			t.Errorf("missing %s", key)
		}
	}
}

func TestTaskTemplateSettingsReference(t *testing.T) {
	for _, tc := range []struct {
		ref, id, kind string
		opt, valid    bool
	}{
		{"work-one", "work-one", "task", true, true},
		{"work-one", "work-one", "subtask", true, true},
		{"work-one", "work-one", "task", false, false},
		{"work-one", "work-two", "task", true, false},
		{"RD-1", "work-one", "task", true, false},
		{"work-one", "work-one", "project", true, false},
	} {
		q := WorkReferenceRequest{Reference: tc.ref, LocatorVersion: 2, TeamID: "team-one", WorkspaceID: "workspace-one", IncludeVersion: true}
		if tc.opt {
			q.IncludeTaskTemplate = true
		}
		r := Reader{Endpoint: "https://api.example/graphql", Client: doerFunc(func(_ context.Context, req *http.Request) (*http.Response, error) {
			var wire struct{ Query string }
			if err := json.NewDecoder(req.Body).Decode(&wire); err != nil || strings.Contains(wire.Query, "isTemplate") != tc.opt || !strings.Contains(wire.Query, "updatedAt") {
				t.Fatalf("unexpected selection %s", wire.Query)
			}
			return response(200, `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","teamId":"team-one","id":"`+tc.id+`","componentType":"`+tc.kind+`","key":null,"keyNumber":null,"updatedAt":"2026-01-02T00:00:00Z","isTemplate":true}}}`), nil
		})}
		if _, err := r.ResolveWorkReference(t.Context(), q); (err == nil) != tc.valid {
			t.Errorf("%#v: %v", tc, err)
		}
	}
}

func TestTaskTemplateSettingsReadCompatibility(t *testing.T) {
	const ref = `{"message":"Cannot query field \"isTemplate\" on type \"ComponentP01CLIWorkReference\".","extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}`
	const detail = `{"message":"Cannot query field \"dueOffsetDays\" on type \"ComponentP06ComponentDetail\".","extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}`
	for _, tc := range []struct{ query, problem, drop string }{
		{workQuery, detail, "dueOffsetDays templateParticipantPreset templateParticipantIds "},
		{workV2Query, strings.Replace(detail, "dueOffsetDays", "templateParticipantPreset", 1), "dueOffsetDays templateParticipantPreset templateParticipantIds "},
		{workV2Query, strings.Replace(detail, "dueOffsetDays", "templateParticipantIds", 1), "dueOffsetDays templateParticipantPreset templateParticipantIds "},
		{workReferenceV2Fields + " isTemplate}}", ref, " isTemplate"},
		{workReferenceV2Fields + " updatedAt isTemplate}}", ref, " isTemplate"},
	} {
		body := `{"errors":[` + tc.problem + `]}`
		for _, test := range []struct {
			status int
			raw    string
			retry  bool
		}{
			{422, body, true},
			{422, `{"data":{},"errors":[` + tc.problem + `]}`, false},
			{422, `{"errors":[` + tc.problem + `,{"message":"unauthorized"}]}`, false},
			{422, strings.Replace(body, "GRAPHQL_VALIDATION_FAILED", "FORBIDDEN", 1), false},
			{422, strings.Replace(body, "ComponentP", "Other", 1), false},
			{403, body, false},
			{500, body, false},
			{200, body, false},
		} {
			calls := 0
			r := Reader{Endpoint: "https://api.example/graphql", Client: doerFunc(func(_ context.Context, req *http.Request) (*http.Response, error) {
				calls++
				var wire struct {
					Query     string
					Variables map[string]string
				}
				if json.NewDecoder(req.Body).Decode(&wire) != nil || wire.Variables["teamId"] != "team-one" {
					t.Fatal("scope changed")
				}
				if calls == 1 {
					return response(test.status, test.raw), nil
				}
				if calls != 2 || wire.Query != strings.Replace(tc.query, tc.drop, "", 1) {
					t.Fatal("incorrect retry", wire.Query)
				}
				return response(422, body), nil
			})}
			var got any
			err := r.read(t.Context(), tc.query, map[string]string{"teamId": "team-one"}, &got)
			if err == nil || (calls == 2) != test.retry {
				t.Errorf("calls=%d status=%d body=%s", calls, test.status, test.raw)
			}
		}
	}
}

func TestWorkspaceTemplateRequiresExactUnscopedTeam(t *testing.T) {
	for _, kind := range []string{"milestone", "project"} {
		r := Reader{Endpoint: "https://api.example/graphql", Client: doerFunc(func(_ context.Context, _ *http.Request) (*http.Response, error) {
			return response(200, `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","teamId":null,"id":"item-one","componentType":"`+kind+`","key":null,"keyNumber":null,"isTemplate":true}}}`), nil
		})}
		q := WorkReferenceRequest{WorkspaceID: "workspace-one", Reference: "item-one", LocatorVersion: 2, IncludeTaskTemplate: true}
		v, err := r.ResolveWorkReference(t.Context(), q)
		if err != nil || !v.IsTemplate || v.TeamID != nil {
			t.Fatal(kind, err)
		}
		for _, ref := range []string{"other-id", "WS-1"} {
			q.Reference = ref
			if _, e := r.ResolveWorkReference(t.Context(), q); e == nil {
				t.Fatal("accepted", ref)
			}
		}
	}
}
