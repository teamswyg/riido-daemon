package acp

import (
	"context"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestCopilotPolicyErrorIsNotACompletedTask(t *testing.T) {
	d := newDriver(agentbridge.StartRequest{})
	d.provider = "copilot"
	d.sessionID = "s"
	d.expectedID = 3
	w := &wireIO{}
	_, _, _ = d.OnRaw(context.Background(), raw(`{"method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Error: You are not authorized to use this Copilot feature, it requires an enterprise or organization policy to be enabled."}}}}`), w)
	e, _, err := d.OnRaw(context.Background(), raw(`{"id":3,"result":{"stopReason":"end_turn"}}`), w)
	if err != nil || len(e) != 1 || e[0].Result.Status != agentbridge.ResultFailed {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestACPToolUpdatesPreserveIdentityAndKind(t *testing.T) {
	d := newDriver(agentbridge.StartRequest{})
	d.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t", "title": "Read file", "kind": "read", "status": "pending"})
	e := d.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t", "status": "in_progress"})
	if len(e) != 1 || e[0].Tool.Name != "Read file" || e[0].Tool.Kind != "read_file" || e[0].Kind != agentbridge.EventToolCallStarted {
		t.Fatal(e)
	}
	e = d.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t", "status": "completed"})
	if len(e) != 1 || e[0].Kind != agentbridge.EventToolCallCompleted || e[0].Tool.Kind != "read_file" {
		t.Fatal(e)
	}
}

func TestACPCancellationAndPrematureExit(t *testing.T) {
	d := newDriver(agentbridge.StartRequest{})
	d.sessionID = "s"
	w := &wireIO{}
	_, err := d.OnTerminate(context.Background(), w)
	if err != nil || len(w.frames) != 1 || w.frames[0]["method"] != "session/cancel" {
		t.Fatalf("%+v %v", w, err)
	}
	e, _ := d.OnProcessExit(context.Background(), agentbridge.ProcessExitStatus{}, w)
	if len(e) != 1 || e[0].Result.Status != agentbridge.ResultFailed {
		t.Fatal(e)
	}
}
