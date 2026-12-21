package claude

import (
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestTranslateResultSuccessSubtypeWithIsErrorFails(t *testing.T) {
	raw := mustParseRaw(t, `{"type":"result","subtype":"success","is_error":true,"result":"Not logged in"}`)
	events := translate(t, raw)
	last := events[len(events)-1]

	if last.Kind != agentbridge.EventResult ||
		last.Result.Status != agentbridge.ResultFailed {
		t.Fatalf("result: %+v", last)
	}
	if strings.Contains(last.Result.Error, "Not logged in") ||
		!strings.Contains(last.Result.Error, "claude auth login") {
		t.Fatalf("error: %q", last.Result.Error)
	}
	if strings.Contains(last.Result.Output, "Not logged in") ||
		!strings.Contains(last.Result.Output, "claude auth login") {
		t.Fatalf("output: %q", last.Result.Output)
	}
}

func TestTranslateResultLoginFailureDoesNotPinSession(t *testing.T) {
	for _, payload := range []string{
		`{"type":"result","subtype":"success","is_error":true,"session_id":"login-session","result":"Not logged in · Please run /login"}`,
		`{"type":"result","subtype":"error_during_execution","is_error":true,"session_id":"login-session","errors":["Not logged in","Run /login"]}`,
		`{"type":"result","subtype":"success","is_error":true,"session_id":"login-session","result":"Failed to authenticate. API Error: 401"}`,
	} {
		events := translate(t, mustParseRaw(t, payload))
		last := events[len(events)-1]
		if last.Kind != agentbridge.EventResult || last.Result.Status != agentbridge.ResultFailed || !last.Result.ProviderAuthRequired {
			t.Fatalf("login failure result: %+v", last)
		}
		for _, ev := range events {
			if ev.Kind == agentbridge.EventSessionIdentified {
				t.Fatalf("login failure pinned a resumable session: %+v", ev)
			}
		}
	}
}

func TestTranslateResultOrdinaryFailureKeepsSessionPin(t *testing.T) {
	events := translate(t, mustParseRaw(t, `{"type":"result","subtype":"error_during_execution","is_error":true,"session_id":"worked-session","errors":["tool crashed"]}`))
	last := events[len(events)-1]
	if last.Result.ProviderAuthRequired || last.Result.Status != agentbridge.ResultFailed {
		t.Fatalf("ordinary failure: %+v", last)
	}
	if events[0].Kind != agentbridge.EventSessionIdentified || events[0].SessionID != "worked-session" {
		t.Fatalf("ordinary failure lost its session pin: %+v", events)
	}
}
