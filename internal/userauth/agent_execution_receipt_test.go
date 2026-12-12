package userauth

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestPersonalCLIExecutionReceipts(t *testing.T) {
	const origin = "https://monolith.riido.io"
	const valid = `{"task_id":"task","thread_id":"thread","agent_id":"agent","assignment_id":"assignment","run_id":"run","assignment_state":"queued","work_status":"queued"}`
	ticket := "riido_cli_session_v1_" + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	for _, tc := range []struct {
		name, action, body string
		ok                 bool
	}{
		{"valid start", "agent-start", valid, true},
		{"valid new run on reply", "agent-send", valid, true},
		{"missing assignment", "agent-start", strings.Replace(valid, `"assignment_id":"assignment",`, "", 1), false},
		{"empty run", "agent-send", strings.Replace(valid, `"run"`, `""`, 1), false},
		{"control in run", "agent-start", strings.Replace(valid, `"run"`, `"run\u001b[2J"`, 1), false},
		{"space in assignment", "agent-send", strings.Replace(valid, `"assignment"`, `"a b"`, 1), false},
		{"duplicate ID", "agent-start", strings.Replace(valid, `"run_id":`, `"run_id":"other","run_id":`, 1), false},
		{"unsupported thread", "agent-start", strings.Replace(valid, `"thread"`, `"thread:1"`, 1), false},
		{"oversized run", "agent-send", strings.Replace(valid, `"run"`, `"`+strings.Repeat("x", 257)+`"`, 1), false},
		{"stop mismatched run", "agent-stop", valid, false},
		{"stop matched run", "agent-stop", strings.NewReplacer(`"thread"`, `"before"`, `"assignment"`, `"previous"`, `"run"`, `"old"`, `"queued"`, `"stopped"`).Replace(valid), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			tr := sessionRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				status := http.StatusOK
				payload := `{"data":{"createCLISessionWriteTicket":"` + ticket + `"}}`
				if r.URL.Path == "/v1/cli/agent-execution" {
					status, payload = http.StatusAccepted, tc.body
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
			})
			c := &Client{config: Config{Resource: origin, Scopes: []string{AgentExecuteScope}}, http: &http.Client{Transport: tr}}
			in := AgentExecution{WorkspaceID: "w", TeamID: "team", TaskID: "task", AgentID: "agent", Action: tc.action, Key: "same-key", Message: "hello"}
			if tc.action != "agent-start" {
				in.ThreadID, in.AssignmentID, in.RunID = "before", "previous", "old"
			}
			if tc.action == "agent-stop" {
				in.Message = ""
			}
			g := Credential{TokenType: "Bearer", Scope: AgentExecuteScope, AccessToken: "approved"}
			result, err := c.ExecuteAgent(t.Context(), g, in, "actor", "parent")
			if calls != 2 {
				t.Fatalf("expected ticket and single submission, got %d calls", calls)
			}
			if tc.ok {
				if err != nil || result.AssignmentID == "" || result.RunID == "" || result.ThreadID == "" {
					t.Fatal("rejected valid receipt", err)
				}
				return
			}
			var remote *Error
			if !errors.As(err, &remote) || remote.Code != "INVALID_RESPONSE" || result != (AgentResult{}) {
				t.Fatal("accepted an unusable receipt or leaked partial fields")
			}
		})
	}
}
