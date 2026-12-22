package claude

import (
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestAuthenticationResultDoesNotPinNativeHistory(t *testing.T) {
	for _, wire := range []string{
		`{"type":"result","subtype":"success","is_error":true,"session_id":"login-attempt","result":"Not logged in"}`,
		`{"type":"result","subtype":"error_during_execution","session_id":"login-attempt","error":"Failed to authenticate"}`,
		`{"type":"result","subtype":"error_during_execution","session_id":"login-attempt","errors":["Invalid authentication credentials"]}`,
		`{"type":"result","subtype":"error_during_execution","session_id":"login-attempt","error":"Request failed","errors":[null,17,"API error: 401 authentication failed"],"result":"Partial response"}`,
	} {
		t.Run(wire, func(t *testing.T) {
			events := translate(t, mustParseRaw(t, wire))
			for _, event := range events {
				if event.Kind == agentbridge.EventSessionIdentified || event.SessionID != "" {
					t.Fatalf("login rejection published a native identity: %+v", event)
				}
			}
			last := events[len(events)-1]
			if last.Kind != agentbridge.EventResult || last.Result.Status != agentbridge.ResultFailed ||
				last.Result.Output != claudeAuthRecoveryMessage || last.Result.Error != claudeAuthRecoveryMessage {
				t.Fatalf("login failure lost recovery guidance: %+v", last)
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
