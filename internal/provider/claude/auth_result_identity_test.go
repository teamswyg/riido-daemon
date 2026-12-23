package claude

import (
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestAuthenticationResultDoesNotPinNativeHistory(t *testing.T) {
	for _, tc := range []struct {
		wire, reason string
	}{
		{`{"type":"result","subtype":"success","is_error":true,"session_id":"login-attempt","result":"Not logged in"}`, claudeAuthRecoveryMessage},
		{`{"type":"result","subtype":"error_during_execution","session_id":"login-attempt","error":"Failed to authenticate"}`, "Failed to authenticate"},
		{`{"type":"result","subtype":"error_during_execution","session_id":"login-attempt","errors":["Invalid authentication credentials"]}`, "Invalid authentication credentials"},
		{`{"type":"result","subtype":"error_during_execution","session_id":"login-attempt","is_error":true,"errors":["Not logged in","Run /login"]}`, "Not logged in\nRun /login"},
		{`{"type":"result","subtype":"error_during_execution","session_id":"login-attempt","error":"Request failed","errors":[null,17,"API error: 401 authentication failed"],"result":"Partial response"}`, "Request failed"},
	} {
		t.Run(tc.wire, func(t *testing.T) {
			events := translate(t, mustParseRaw(t, tc.wire))
			for _, event := range events {
				if event.Kind == agentbridge.EventSessionIdentified || event.SessionID != "" {
					t.Fatalf("login rejection published a native identity: %+v", event)
				}
			}
			last := events[len(events)-1]
			if last.Kind != agentbridge.EventResult || last.Result.Status != agentbridge.ResultFailed ||
				last.Result.Output != claudeAuthRecoveryMessage || last.Result.Error != tc.reason {
				t.Fatalf("login failure lost recovery guidance or native reason: %+v", last)
			}
		})
	}
}

func TestNonAuthenticationResultStillIdentifiesSession(t *testing.T) {
	for _, tc := range []struct {
		wire   string
		status agentbridge.ResultStatus
	}{
		{`{"type":"result","subtype":"success","session_id":"native-history","result":"The example explains: not logged in"}`, agentbridge.ResultCompleted},
		{`{"type":"result","subtype":"error_during_execution","session_id":"native-history","error":"Compilation failed"}`, agentbridge.ResultFailed},
		{`{"type":"result","subtype":"cancelled","session_id":"native-history","result":"Not logged in"}`, agentbridge.ResultCancelled},
	} {
		t.Run(tc.wire, func(t *testing.T) {
			events := translate(t, mustParseRaw(t, tc.wire))
			if events[0].Kind != agentbridge.EventSessionIdentified || events[0].SessionID != "native-history" ||
				events[len(events)-1].Result.Status != tc.status {
				t.Fatalf("ordinary result identity/status changed: %+v", events)
			}
		})
	}
}

func TestAuthenticationResultDoesNotReleasePendingNativeHistory(t *testing.T) {
	driver := &protocolDriver{
		req: agentbridge.StartRequest{ResumeSessionID: "established-history"},
		historyEvents: []agentbridge.Event{{Kind: agentbridge.EventProgress, NativeHistory: &agentbridge.NativeHistoryMessage{
			SessionID: "established-history", MessageID: "external-message", Role: "agent", Body: "Reviewed the sample widget",
		}}},
	}
	events, _, err := driver.OnRaw(t.Context(), mustParseRaw(t, `{"type":"result","subtype":"error_during_execution","session_id":"established-history","errors":["Not logged in"]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind == agentbridge.EventSessionIdentified || event.NativeHistory != nil {
			t.Fatalf("authentication failure confirmed retained history: %+v", event)
		}
	}
	if len(driver.historyEvents) != 1 {
		t.Fatal("authentication failure consumed pending history")
	}
}
