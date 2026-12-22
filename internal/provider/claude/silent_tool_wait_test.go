package claude

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestSilentToolWaitRequiresBoundedCorrelatedForegroundCall(t *testing.T) {
	for _, tc := range []struct {
		name, sid, tool, input string
		want                   bool
	}{
		{"owned", "session", "Bash", `{"command":"wait","timeout":400}`, true},
		{"foreign", "other", "Bash", `{"command":"wait","timeout":400}`, false},
		{"unidentified", "", "Bash", `{"command":"wait","timeout":400}`, false},
		{"missing timeout", "session", "Bash", `{"command":"wait"}`, false},
		{"zero", "session", "Bash", `{"command":"wait","timeout":0}`, false},
		{"negative", "session", "Bash", `{"command":"wait","timeout":-1}`, false},
		{"fractional", "session", "Bash", `{"command":"wait","timeout":0.5}`, false},
		{"string timeout", "session", "Bash", `{"command":"wait","timeout":"400"}`, false},
		{"background", "session", "Bash", `{"command":"wait","timeout":400,"run_in_background":true}`, false},
		{"malformed background", "session", "Bash", `{"command":"wait","timeout":400,"run_in_background":"false"}`, false},
		{"other tool", "session", "Read", `{"command":"wait","timeout":400}`, false},
		{"empty command", "session", "Bash", `{"command":" ","timeout":400}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, _ := NewProtocolDriver(agentbridge.StartRequest{ResumeSessionID: "session"})
			if _, _, err := d.OnRaw(t.Context(), mustParseRaw(t, `{"type":"system","subtype":"init","session_id":"session"}`), nil); err != nil {
				t.Fatal(err)
			}
			if _, _, err := d.OnRaw(t.Context(), mustParseRaw(t, fmt.Sprintf(`{"type":"assistant","session_id":%q,"message":{"content":[{"type":"tool_use","id":"wait","name":%q,"input":%s}]}}`, tc.sid, tc.tool, tc.input)), nil); err != nil {
				t.Fatal(err)
			}
			if got := d.(agentbridge.ProtocolIdleGrace).ConsumeIdleGrace(); got != tc.want {
				t.Fatalf("allowance=%v want=%v", got, tc.want)
			}
		})
	}
}

func TestSilentToolWaitCannotBeRenewedOrSurviveCompletion(t *testing.T) {
	for _, end := range []string{"expiry", "complete", "failure", "result", "close", "cap"} {
		t.Run(end, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, _ := NewProtocolDriver(agentbridge.StartRequest{ResumeSessionID: "session"})
				send := func(s string) {
					t.Helper()
					if _, _, err := d.OnRaw(t.Context(), mustParseRaw(t, s), nil); err != nil {
						t.Fatal(err)
					}
				}
				send(`{"type":"system","subtype":"init","session_id":"session"}`)
				timeout := 400
				if end == "cap" {
					timeout = 999999999
				}
				frame := fmt.Sprintf(`{"type":"assistant","session_id":"session","message":{"content":[{"type":"tool_use","id":"wait","name":"Bash","input":{"command":"wait","timeout":%d}}]}}`, timeout)
				send(frame)
				if !d.(agentbridge.ProtocolIdleGrace).ConsumeIdleGrace() {
					t.Fatal("missing initial allowance")
				}
				switch end {
				case "expiry":
					time.Sleep(350 * time.Millisecond)
					send(frame)
					time.Sleep(60 * time.Millisecond)
				case "cap":
					time.Sleep(maxSilentToolWait + time.Millisecond)
				case "complete", "failure":
					send(fmt.Sprintf(`{"type":"user","session_id":"session","message":{"content":[{"type":"tool_result","tool_use_id":"wait","is_error":%t,"content":"done"}]}}`, end == "failure"))
					send(frame)
				case "result":
					send(`{"type":"result","session_id":"session","result":"done"}`)
				case "close":
					d.OnClose(t.Context(), nil)
				}
				if d.(agentbridge.ProtocolIdleGrace).ConsumeIdleGrace() {
					t.Fatal("expired or finished tool renewed allowance")
				}
			})
		})
	}
}

func TestSilentToolWaitKeepsSessionIdentityWhenTextIsDeduplicated(t *testing.T) {
	for _, sid := range []string{"session", "foreign"} {
		t.Run(sid, func(t *testing.T) {
			d, _ := NewProtocolDriver(agentbridge.StartRequest{ResumeSessionID: "session"})
			send := func(frame string) {
				if _, _, err := d.OnRaw(t.Context(), mustParseRaw(t, frame), nil); err != nil {
					t.Fatal(err)
				}
			}
			send(`{"type":"system","subtype":"init","session_id":"session"}`)
			send(`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"waiting"}}}`)
			send(fmt.Sprintf(`{"type":"assistant","session_id":%q,"message":{"content":[{"type":"text","text":"waiting"},{"type":"tool_use","id":"wait","name":"Bash","input":{"command":"wait","timeout":400}}]}}`, sid))
			if d.(agentbridge.ProtocolIdleGrace).ConsumeIdleGrace() != (sid == "session") {
				t.Fatal("deduplication lost session correlation")
			}
		})
	}
}
