package userauth

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAgentExecutionUsesPersonalGrantAndBoundTicket(t *testing.T) {
	const origin = "https://monolith.riido.io"
	ticket := "riido_cli_session_v1_" + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	calls := 0
	tr := sessionRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		status := 200
		body := ""
		switch r.URL.String() {
		case origin + "/graphql":
			if r.Header.Get("Authorization") != "Bearer approved" || strings.Contains(string(raw), "secret-text") || !strings.Contains(string(raw), `"readSessionId":"parent"`) || !strings.Contains(string(raw), `"threadId":"agent"`) || !strings.Contains(string(raw), `"contentDigest":"`) {
				t.Fatal("issuer scope or payload")
			}
			body = `{"data":{"createCLISessionWriteTicket":"` + ticket + `"}}`
		case "https://ai-api.riido.io/v1/cli/agent-execution":
			if r.Header.Get("Authorization") != "Bearer "+ticket || !strings.Contains(string(raw), "secret-text") {
				t.Fatal("incorrect execution credential or message")
			}
			body = `{"task_id":"task","thread_id":"thread","agent_id":"agent","assignment_id":"assignment","run_id":"run","assignment_state":"queued","work_status":"queued"}`
			status = http.StatusAccepted
		default:
			t.Fatal("wrong host")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": []string{"application/json"}}}, nil
	})
	c := &Client{config: Config{Resource: origin, Scopes: []string{AgentExecuteScope}}, http: &http.Client{Transport: tr}}
	g := Credential{AccessToken: "approved", TokenType: "Bearer", Scope: AgentExecuteScope}
	in := AgentExecution{WorkspaceID: "w", TeamID: "team", TaskID: "task", AgentID: "agent", Key: "req", Message: "secret-text", Action: "agent-start"}
	if _, err := c.ExecuteAgent(context.Background(), g, in, "actor", ""); err == nil || calls != 0 {
		t.Fatal("missing login accepted")
	}
	result, err := c.ExecuteAgent(context.Background(), g, in, "actor", "parent")
	if err != nil || calls != 2 || result.AssignmentID != "assignment" {
		t.Fatal(err, calls)
	}
	g.Scope = SessionWriteScope
	if _, err = c.ExecuteAgent(context.Background(), g, in, "actor", "parent"); err == nil || calls != 2 {
		t.Fatal("session scope accepted")
	}
}
