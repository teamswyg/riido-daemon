package userauth

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAgentMentionInputLimits(t *testing.T) {
	// The budget includes the escaped label, the mention and non-blank paragraphs.
	const fixed = `<p><span data-type="agent-mention" data-mention-kind="agent" data-mention-id="agent">@&amp;</span> &lt;</p><p></p>`
	boundary := "  <\r\n \r\n" + strings.Repeat("x", (128<<10)-len(fixed)) + " "
	for _, tc := range []struct {
		key, message string
		valid        bool
	}{
		{"qa:123", "test", true},
		{"QA번호-1", strings.Repeat("가", 5334), true},
		{strings.Repeat("한", 42) + "ab", boundary, true},
		{strings.Repeat("한", 43), "test", false},
		{" \t ", "test", false},
		{"", "test", false},
		{"a\x00", "test", false},
		{"a\xff", "test", false},
		{"ok", " \n", false},
		{"ok", "a\x00", false},
		{"ok", strings.TrimSpace(boundary) + "x", false},
		{"ok", strings.Repeat("&", 27000), false},
		{"ok", strings.Repeat(`"`, 100000), true},
		{"ok", strings.Repeat("\x1c", 16001), false},
		{"ok", strings.Repeat("x\u2028", 17000), false},
	} {
		in := AgentExecution{WorkspaceID: "w", TeamID: "team", TaskID: "task", AgentID: "agent", AgentName: "&", ViaComment: true, Action: "agent-start", Key: tc.key, Message: tc.message}
		if in.Valid() != tc.valid {
			t.Errorf("key=%q message bytes=%d want valid=%v", tc.key, len(tc.message), tc.valid)
		}
		in.ViaComment = false
		in.AgentName = ""
		if in.Valid() {
			t.Errorf("bypassed direct run limits: key=%q bytes=%d", tc.key, len(tc.message))
		}
	}
}

func TestAgentMentionPreservesRequestIdentity(t *testing.T) {
	for _, key := range []string{"old-key_1.2", " QA번호:1 "} {
		message := strings.Repeat("가", 5334)
		tr := sessionRoundTrip(func(r *http.Request) (*http.Response, error) {
			var payload struct {
				Variables struct{ Input map[string]string }
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if r.URL.Path != "/graphql" || payload.Variables.Input["requestId"] != key || payload.Variables.Input["instruction"] != message {
				t.Fatal("mention identity or instruction changed")
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":{"requestCLIAgentWork":"comment"}}`)), Header: http.Header{"Content-Type": []string{"application/json"}}}, nil
		})
		c := &Client{config: Config{Resource: "https://monolith.riido.io", Scopes: []string{AgentExecuteScope}}, http: &http.Client{Transport: tr}}
		g := Credential{AccessToken: "approved", TokenType: "Bearer", Scope: AgentExecuteScope}
		in := AgentExecution{WorkspaceID: "w", TeamID: "team", TaskID: "task", AgentID: "agent", ViaComment: true, Action: "agent-start", Key: key, Message: message}
		if got, err := c.RequestAgentMention(t.Context(), g, in, "actor", "parent"); err != nil || got != "comment" {
			t.Fatalf("mention: %q %v", got, err)
		}
	}
}

func TestAgentMentionDoesNotWidenDirectExecution(t *testing.T) {
	in := AgentExecution{WorkspaceID: "w", TeamID: "team", TaskID: "task", AgentID: "agent", Action: "agent-start", Key: "legacy-key", Message: strings.Repeat("x", 16000)}
	if !in.Valid() {
		t.Fatal("direct execution must still accept 16,000 bytes")
	}
	in.Message += "x"
	if in.Valid() {
		t.Fatal("direct execution accepted a long message")
	}
	in.ViaComment = true
	if !in.Valid() {
		t.Fatal("comment rejected above direct message limit")
	}
	in.ThreadID = "thread"
	if in.Valid() {
		t.Fatal("comment accepted direct execution target")
	}
}
