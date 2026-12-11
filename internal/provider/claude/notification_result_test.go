package claude

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/session"
	"github.com/teamswyg/riido-daemon/internal/process"
)

// Claude 2.1.345 emits this result while recovering an interrupted background
// task, before it starts the user frame already queued on stdin.
const notificationResult = `{"type":"result","subtype":"success","is_error":false,"result":"","num_turns":0,"duration_api_ms":0,"stop_reason":null,"origin":{"kind":"task-notification"},"session_id":"session","result_index":0,"usage":{"input_tokens":1}}`

func TestNotificationResultDoesNotFinishSubmittedTurn(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		t.Run(fmt.Sprint(timeout), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				child := process.NewFakeRunning()
				defer child.EmitExit(0, nil)
				driver, _ := NewProtocolDriver(agentbridge.StartRequest{Prompt: "continue deployment", ResumeSessionID: "session"})
				sess, err := session.Start(t.Context(), session.Config{Adapter: integrationAdapter{}, Process: &process.Fake{NextRunning: child}, ProtocolDriver: driver, Spawn: process.Command{Executable: "fake"}, SemanticIdle: 100 * time.Millisecond, HardTimeout: time.Second})
				if err != nil {
					t.Fatal(err)
				}
				go func() {
					for range sess.Events() {
					}
				}()
				<-child.StdinRecv()
				send := func(s string) { child.EmitStdout([]byte(s + "\n")); synctest.Wait() }
				send(`{"type":"system","subtype":"init","session_id":"session"}`)
				for range 3 {
					time.Sleep(30 * time.Millisecond)
					send(notificationResult)
					select {
					case r := <-sess.Result():
						t.Fatalf("internal notification terminated queued user request: %+v", r)
					default:
					}
				}
				if timeout {
					time.Sleep(20 * time.Millisecond)
				} else {
					send(`{"type":"result","subtype":"success","session_id":"session","result":"existing deployment verified","num_turns":1,"user_message_uuid":"user-request"}`)
				}
				synctest.Wait()
				r := <-sess.Result()
				if timeout {
					if r.Status != agentbridge.ResultTimeout || r.Error != "semantic idle timeout" {
						t.Fatalf("notification extended watchdog: %+v", r)
					}
				} else if r.Status != agentbridge.ResultCompleted || r.Output != "existing deployment verified" || r.SessionID != "session" {
					t.Fatalf("user result lost: %+v", r)
				}
				select {
				case frame := <-child.StdinRecv():
					t.Fatalf("request resent: %s", frame)
				default:
				}
			})
		})
	}
}

func TestResultOriginPreservesUserErrorsAndEmptyResults(t *testing.T) {
	for _, tc := range []struct {
		name    string
		payload map[string]any
		ignored bool
	}{
		{"notification", map[string]any{"origin": map[string]any{"kind": "task-notification"}}, true},
		{"notification with text", map[string]any{"origin": map[string]any{"kind": "task-notification"}, "result": "internal result"}, true},
		{"notification error", map[string]any{"origin": map[string]any{"kind": "task-notification"}, "is_error": true}, true},
		{"legacy empty user result", map[string]any{"num_turns": float64(0), "result": ""}, false},
		{"startup failure", map[string]any{"is_error": true, "subtype": "error_during_execution", "errors": []any{"login required"}}, false},
		{"unknown origin", map[string]any{"origin": map[string]any{"kind": "future-user-kind"}}, false},
		{"malformed origin", map[string]any{"origin": "task-notification"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := translateResult(agentbridge.RawEvent{Type: "result", Payload: tc.payload})
			if tc.ignored {
				if len(events) != 0 {
					t.Fatalf("internal result emitted events: %+v", events)
				}
				return
			}
			if len(events) != 1 || events[0].Kind != agentbridge.EventResult {
				t.Fatalf("user terminal lost: %+v", events)
			}
			if tc.name == "startup failure" && (events[0].Result.Status != agentbridge.ResultFailed || events[0].Result.Error != "login required") {
				t.Fatalf("failure lost: %+v", events)
			}
		})
	}
}
