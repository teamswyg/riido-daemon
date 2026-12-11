package claude

import (
	"context"
	"fmt"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestToolProgressOnlyKeepsCurrentRunningToolAlive(t *testing.T) {
	d, _ := NewProtocolDriver(agentbridge.StartRequest{ResumeSessionID: "session"})
	send := func(frame string) []agentbridge.Event {
		t.Helper()
		events, _, err := d.OnRaw(context.Background(), mustParseRaw(t, frame), nil)
		if err != nil {
			t.Fatal(err)
		}
		return events
	}
	send(`{"type":"system","subtype":"init","session_id":"session"}`)
	send(`{"type":"assistant","session_id":"session","message":{"content":[{"type":"tool_use","id":"build","name":"Bash","input":{}}]}}`)
	for _, tc := range []struct {
		name, id, sid, elapsed string
		want                   bool
	}{
		{"current", "build", "session", "30", true},
		{"duplicate", "build", "session", "30", false},
		{"regression", "build", "session", "20", false},
		{"other tool", "other", "session", "60", false},
		{"other session", "build", "other", "60", false},
		{"missing session", "build", "", "60", false},
		{"negative", "build", "session", "-1", false},
		{"malformed", "build", "session", `"60"`, false},
		{"advancing", "build", "session", "60", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := send(fmt.Sprintf(`{"type":"tool_progress","session_id":%q,"tool_use_id":%q,"tool_name":"Bash","elapsed_time_seconds":%s}`, tc.sid, tc.id, tc.elapsed))
			active := false
			for _, e := range events {
				active = active || e.Kind.IsSemanticActivity()
			}
			if active != tc.want {
				t.Fatalf("semantic activity=%v want=%v events=%+v", active, tc.want, events)
			}
		})
	}
	send(`{"type":"user","session_id":"session","message":{"content":[{"type":"tool_result","tool_use_id":"build","content":"ok"}]}}`)
	for _, e := range send(`{"type":"tool_progress","session_id":"session","tool_use_id":"build","elapsed_time_seconds":90}`) {
		if e.Kind.IsSemanticActivity() {
			t.Fatal("completed tool kept session alive")
		}
	}
}
