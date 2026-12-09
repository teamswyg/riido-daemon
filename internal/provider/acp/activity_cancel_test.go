package acp

import (
	"context"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestThoughtProgressResetsSemanticIdleWithoutPublishingThoughtText(t *testing.T) {
	d := newDriver(agentbridge.StartRequest{})
	d.sessionID = "s"
	e, _, err := d.OnRaw(context.Background(), raw(`{"method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"native provider thought"}}}}`), &wireIO{})
	if err != nil || len(e) != 1 || e[0].Kind != agentbridge.EventSemanticActivity || e[0].Text != "" {
		t.Fatalf("thinking made no private semantic progress: %+v %v", e, err)
	}
}

func TestActiveCancellationDrainsPromptResultBeforeProcessExit(t *testing.T) {
	d := newDriver(agentbridge.StartRequest{})
	d.sessionID = "s"
	d.expectedID = 3
	w := &wireIO{}
	wait, err := d.OnTerminate(context.Background(), w)
	if err != nil || !wait || w.closed || len(w.frames) != 1 || w.frames[0]["method"] != "session/cancel" {
		t.Fatalf("cancellation not drainable: wait=%v io=%+v err=%v", wait, w, err)
	}
	e, _, err := d.OnRaw(context.Background(), raw(`{"id":3,"result":{"stopReason":"cancelled"}}`), w)
	if err != nil || len(e) != 1 || e[0].Result.Status != agentbridge.ResultCancelled || !w.closed {
		t.Fatalf("cancellation result=%+v err=%v", e, err)
	}
	if e, err := d.OnProcessExit(context.Background(), agentbridge.ProcessExitStatus{}, w); err != nil || len(e) != 0 {
		t.Fatalf("duplicate terminal result: %+v %v", e, err)
	}
}
