package session

import (
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/provider/claude"
)

func runClaudeIdentityResult(t *testing.T, resume, returned, output string, failed bool) (agentbridge.Result, []agentbridge.Event) {
	t.Helper()
	return runClaudeIdentityPayload(t, resume, map[string]any{
		"session_id": returned, "subtype": "success", "is_error": failed, "result": output,
	})
}

func runClaudeIdentityPayload(t *testing.T, resume string, payload map[string]any) (agentbridge.Result, []agentbridge.Event) {
	t.Helper()
	adapter := &recordingAdapter{name: "claude", parser: &recordingParser{}, translateFn: func(agentbridge.RawEvent) ([]agentbridge.Event, []agentbridge.Command, error) {
		return claude.Translate(agentbridge.RawEvent{Source: agentbridge.RawSourceStdout, Type: "result", Payload: payload})
	}}
	scenario := startToolGateScenario(t, "sample-retry", adapter, func(cfg *Config) { cfg.Request.ResumeSessionID = resume })
	go scenario.running.EmitStdout([]byte("result"))
	result := waitResult(t, scenario.session, time.Second)
	var events []agentbridge.Event
	for event := range scenario.session.Events() {
		events = append(events, event)
	}
	return result, events
}

func TestLoginErrorArrayPreservesReasonUsageAndRequestedIdentity(t *testing.T) {
	for _, resume := range []string{"", "established-history"} {
		t.Run(resume, func(t *testing.T) {
			result, events := runClaudeIdentityPayload(t, resume, map[string]any{
				"session_id": "login-attempt",
				"subtype":    "error_during_execution",
				"is_error":   true,
				"errors":     []any{"Not logged in", "Run /login"},
				"usage":      map[string]any{"input_tokens": float64(7)},
			})
			if result.Status != agentbridge.ResultFailed || result.SessionID != resume || result.Error != "Not logged in\nRun /login" ||
				!strings.Contains(result.Output, "claude auth login") || result.Usage.PromptTokens != 7 {
				t.Fatalf("login failure lost native evidence or requested identity: %+v", result)
			}
			for _, event := range events {
				if event.Kind == agentbridge.EventSessionIdentified || event.NativeHistory != nil {
					t.Fatalf("login rejection published history: %+v", event)
				}
			}
		})
	}
}

func TestLoginOnlyResultLeavesInitialRetryUnpinned(t *testing.T) {
	failed, events := runClaudeIdentityResult(t, "", "login-attempt", "Not logged in", true)
	if failed.Status != agentbridge.ResultFailed || failed.SessionID != "" || !strings.Contains(failed.Error, "claude auth login") {
		t.Fatalf("initial login failure became native history: %+v", failed)
	}
	for _, event := range events {
		if event.Kind == agentbridge.EventSessionIdentified || event.NativeHistory != nil {
			t.Fatalf("login-only history published: %+v", event)
		}
	}
	// The server can now authorize a fresh attempt in the same conversation.
	// Once it succeeds, subsequent runs must use its confirmed identity.
	retry, _ := runClaudeIdentityResult(t, "", "signed-in-history", "Updated the sample widget", false)
	if retry.Status != agentbridge.ResultCompleted || retry.SessionID != "signed-in-history" {
		t.Fatalf("authorized retry failed: %+v", retry)
	}
	resumed, _ := runClaudeIdentityResult(t, retry.SessionID, retry.SessionID, "Reviewed the sample widget", false)
	if resumed.Status != agentbridge.ResultCompleted || resumed.SessionID != retry.SessionID {
		t.Fatalf("successful retry lost continuity: %+v", resumed)
	}
}

func TestResumedLoginFailurePreservesEstablishedIdentity(t *testing.T) {
	for _, returned := range []string{"", "established-history", "login-attempt"} {
		t.Run(returned, func(t *testing.T) {
			failed, events := runClaudeIdentityResult(t, "established-history", returned, "Not logged in", true)
			if failed.Status != agentbridge.ResultFailed || failed.SessionID != "established-history" || !strings.Contains(failed.Error, "claude auth login") {
				t.Fatalf("login rejection masked or replaced established history: %+v", failed)
			}
			for _, event := range events {
				if event.Kind == agentbridge.EventSessionIdentified || event.NativeHistory != nil {
					t.Fatalf("login rejection confirmed history: %+v", event)
				}
			}
			resumed, _ := runClaudeIdentityResult(t, failed.SessionID, "established-history", "Completed the sample update", false)
			if resumed.Status != agentbridge.ResultCompleted || resumed.SessionID != "established-history" {
				t.Fatalf("same-session retry failed: %+v", resumed)
			}
		})
	}
	foreign, _ := runClaudeIdentityResult(t, "established-history", "foreign-history", "Updated a different project", false)
	if foreign.Status != agentbridge.ResultBlocked || foreign.SessionID != "established-history" || foreign.Output != "" {
		t.Fatalf("login handling weakened foreign-history rejection: %+v", foreign)
	}
}
