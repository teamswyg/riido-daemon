package codex

import (
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestOwnedThreadReplyRejectsUnidentifiedNotifications(t *testing.T) {
	for _, resume := range []string{"", "parent"} {
		name := "start"
		if resume != "" {
			name = "resume"
		}
		t.Run(name, func(t *testing.T) {
			driver, err := NewProtocolDriver(agentbridge.StartRequest{Prompt: "Summarize a fictional change", ResumeSessionID: resume})
			if err != nil {
				t.Fatal(err)
			}
			d := driver.(*protocolDriver)
			io := newRecordingIO()
			if err := d.OnStart(t.Context(), io); err != nil {
				t.Fatal(err)
			}
			if _, _, err := d.OnRaw(t.Context(), makeResponse(1, map[string]any{}), io); err != nil {
				t.Fatal(err)
			}
			state := agentbridge.State{}
			// These cannot belong to our request: its turn/start is sent only
			// after the pending thread reply establishes the parent identity.
			for _, method := range []string{
				"turn/completed", "turn_completed",
				"thread/started", "thread/resumed", "thread_started", "thread_resumed",
				"turn/started", "turn_started", "agent_message", "item/agentMessage/delta",
				"error", "turn/error", "turn_error", "turn/failed",
				"thread/status/changed", "thread_status_changed",
			} {
				raw := makeNotification(method, map[string]any{
					"text":   "Unrelated reply",
					"delta":  "Unrelated reply",
					"output": "Unrelated reply",
					"status": "idle",
					"error":  map[string]any{"message": "Unrelated failure"},
					"turn":   map[string]any{"status": "completed"},
				})
				events, commands, err := d.OnRaw(t.Context(), raw, io)
				if err != nil || len(events) != 0 || len(commands) != 0 {
					t.Fatalf("notification before thread reply escaped (%s): events=%+v commands=%+v err=%v", method, events, commands, err)
				}
			}
			if d.threadID != "" || d.owned.id != "" || d.turnStarted || d.lastRuntimeError != "" || d.sawAssistantOutput {
				t.Fatal("unidentified notification changed owned state")
			}
			for _, raw := range []agentbridge.RawEvent{
				makeResponse(2, map[string]any{"thread": map[string]any{"id": "parent"}}),
				makeResponse(3, map[string]any{"turn": map[string]any{"id": "parent-turn", "status": "inProgress"}}),
				makeNotification("item/completed", map[string]any{"threadId": "parent", "turnId": "parent-turn", "item": map[string]any{"id": "answer", "type": "agentMessage", "phase": "final_answer", "text": "Parent summary"}}),
				makeNotification("turn/completed", map[string]any{"threadId": "parent", "turn": map[string]any{"id": "parent-turn", "status": "completed"}}),
			} {
				events, _, err := d.OnRaw(t.Context(), raw, io)
				if err != nil {
					t.Fatal(err)
				}
				for _, event := range events {
					state, _ = agentbridge.Reduce(state, event, nil)
				}
			}
			if state.Result.Status != agentbridge.ResultCompleted || state.Result.Output != "Parent summary" || state.Result.SessionID != "parent" {
				t.Fatalf("correlated parent result: %+v", state.Result)
			}
		})
	}
}
