package userauth

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCLIMutationConversionReceipt(t *testing.T) {
	for _, tc := range []struct {
		input              any
		kind, idKey, field string
	}{
		{IntakeChange{Action: "APPROVE", IntakeID: "source", TeamID: "team", Destination: "task"}, "component", "id", "componentId"},
		{IntakeChange{Action: "APPROVE", IntakeID: "source", TeamID: "team", Destination: "backlog"}, "backlog", "id", "backlogId"},
		{MeetingChange{Action: "CONVERT_CARD", TeamID: "team"}, "component", "work_id", "componentId"},
	} {
		ctx, r := WithPlanningReceipt(t.Context(), tc.input)
		payload := map[string]any{}
		if r == nil || requestPlanningReceipt(ctx, tc.input, payload) != r || payload["extensions"].(map[string]string)["riidoPlanning"] != "full" {
			t.Errorf("missing receipt for %T", tc.input)
			continue
		}
		for _, scenario := range []string{"saved", "wrong-type", "failure", "wrong-id", "legacy", "no-title"} {
			receipt := map[string]any{"id": "converted", "action": planningAction(tc.input), "conversionType": tc.kind, "status_code": 200, "title": "original", "keyNumber": "RD-3", "branchName": "RD-3-original"}
			switch scenario {
			case "wrong-type":
				receipt["conversionType"] = "other"
			case "failure":
				receipt["status_code"] = 500
			case "wrong-id":
				receipt["id"] = "other"
			case "legacy":
				receipt = nil
			case "no-title":
				delete(receipt, "title")
			}
			raw, _ := json.Marshal(map[string]any{"extensions": map[string]any{"riidoPlanning": receipt}})
			r.capture(raw, "converted")
			out := map[string]any{tc.idKey: "converted"}
			r.AddTo(out, tc.input)
			if scenario == "saved" {
				if out[tc.field] != "converted" || out["title"] != "original" || out["keyNumber"] != "RD-3" || out["branchName"] != "RD-3-original" || out["conversionType"] != tc.kind || out["success"] != true || out["status_code"] != 200 {
					t.Errorf("incomplete result %#v", out)
				}
			} else if out["planningDataWarning"] == nil || out["success"] != nil || out["title"] != nil || out[tc.idKey] != "converted" {
				t.Errorf("%s: %#v", scenario, out)
			}
		}
	}
}

func TestCLIMutationPerID(t *testing.T) {
	member, label := "one", "two"
	for _, q := range []any{WorkChange{Action: "UPDATE", WorkspaceID: "workspace", TeamID: "team", WorkFields: WorkFields{AddMember: &member, RemoveLabel: &label}}, ProjectChange{Action: "UPDATE", Kind: "project", WorkspaceID: "workspace", AddMember: &member, RemoveLabel: &label}, ProjectChange{Action: "UPDATE", Kind: "milestone", WorkspaceID: "workspace", Attributes: map[string]any{"addMemberIds": []any{member}, "removeLabelIds": []any{label}}}} {
		ctx, r := WithComponentReceipt(t.Context(), true)
		kind := "task"
		if project, ok := q.(ProjectChange); ok {
			kind = project.Kind
		}
		payload := map[string]any{}
		if requestComponentReceipt(ctx, q, payload) != r || payload["extensions"].(map[string]string)["riidoRelations"] != "full" {
			t.Fatal(q)
		}
		for _, scenario := range []string{"saved", "missing", "bad-id", "missing-status", "bad-status", "no-op", "legacy"} {
			first := map[string]any{"action": "add", "member_id": member, "status_code": 201}
			second := map[string]any{"action": "remove", "label_id": label, "status_code": 200}
			item := map[string]any{"componentId": "target", "componentType": kind, "title": "original", "updated_fields": []string{"labels", "members"}, "results": []any{first, second}}
			switch scenario {
			case "missing":
				item["results"] = []any{first}
			case "bad-id":
				second["label_id"] = "different"
			case "bad-status":
				first["status_code"] = 500
			case "missing-status":
				delete(second, "status_code")
			case "no-op":
				second["status_code"] = 0
			case "legacy":
				delete(item, "results")
			}
			raw, _ := json.Marshal(map[string]any{"extensions": map[string]any{"riidoComponent": item}})
			r.capture(raw, "target")
			out := map[string]any{}
			r.AddTo(out)
			rows, _ := out["results"].([]map[string]any)
			if scenario == "saved" || scenario == "no-op" {
				if len(rows) != 2 || out["atomic"] != true || rows[0]["member_id"] != member || rows[0]["status_code"] != 201 || rows[0]["success"] != true || rows[1]["label_id"] != label || rows[1]["action"] != "remove" || out["component_id"] != "target" || out["workspace_id"] != "workspace" {
					t.Errorf("%s: %#v", scenario, out)
					continue
				}
				if scenario == "no-op" && (rows[1]["changed"] != false || rows[1]["status_code"] != nil || out["success"] != false) {
					t.Errorf("invented write %#v", out)
				}
				if scenario == "saved" && out["success"] != true {
					t.Error(out)
				}
			} else if len(rows) != 0 || out["success"] != nil || out["relationDataWarning"] == nil || out["componentId"] != "target" {
				t.Errorf("%s: %#v", scenario, out)
			}
		}
	}
}

func TestCLIMutationAgentComment(t *testing.T) {
	for _, v := range []string{`{"id":"comment","status":201,"parentCommentId":null}`, `{"id":"other","status":201,"parentCommentId":null}`, `{"id":"comment","status":400,"parentCommentId":null}`, `{"id":"comment","status":201,"parentCommentId":"other"}`, `{"id":"comment","status":201}`, `null`} {
		requested := 0
		tr := sessionRoundTrip(func(r *http.Request) (*http.Response, error) {
			requested++
			var payload struct{ Extensions map[string]string }
			if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Extensions["riidoComment"] != "full" {
				t.Fatal("missing comment request")
			}
			raw := `{"data":{"requestCLIAgentWork":"comment"},"extensions":{"riidoComment":` + v + `}}`
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(raw)), Header: http.Header{"Content-Type": []string{"application/json"}}}, nil
		})
		c := &Client{config: Config{Resource: "https://monolith.riido.io", Scopes: []string{AgentExecuteScope}}, http: &http.Client{Transport: tr}}
		g := Credential{AccessToken: "approved", TokenType: "Bearer", Scope: AgentExecuteScope}
		in := AgentExecution{WorkspaceID: "w", TeamID: "team", TaskID: "task", AgentID: "agent", ViaComment: true, Action: "agent-start", Key: "key", Message: "message"}
		ctx, receipt := WithAgentCommentReceipt(t.Context())
		id, err := c.RequestAgentMention(ctx, g, in, "actor", "parent")
		if err != nil || id != "comment" || requested != 1 {
			t.Fatal(err, id, requested)
		}
		if v == `{"id":"comment","status":201,"parentCommentId":null}` {
			if receipt.ID != id || receipt.Status != 201 || receipt.ParentCommentID != nil {
				t.Error(receipt)
			}
		} else if receipt.ID != "" {
			t.Errorf("malformed receipt accepted %s", v)
		}
	}
}
