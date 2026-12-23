package supervisor

import (
	"strings"
	"testing"

	"github.com/teamswyg/riido-contracts/assignment"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestStructuredDeliveryPreservesToolIdentityAndBoundsArguments(t *testing.T) {
	d := &progressDelivery{wake: make(chan struct{}, 1)}
	for _, id := range []string{"tool-1", "tool-2"} {
		d.enqueue(agentbridge.Event{Kind: agentbridge.EventToolCallCompleted, Tool: agentbridge.ToolRef{ID: id, Name: "Bash", Args: map[string]string{"command": id}}})
	}
	if len(d.queue) != 2 {
		t.Fatal("distinct tool calls were merged")
	}
	for _, id := range []string{"tool-1", "tool-2"} {
		ev, ok := d.next()
		if !ok || ev.Tool.ID != id || ev.Tool.Args["command"] != id {
			t.Fatalf("tool identity changed: %+v", ev)
		}
	}
	if d.bytes != 0 {
		t.Fatalf("queue bytes not released: %d", d.bytes)
	}
	d.enqueue(agentbridge.Event{Kind: agentbridge.EventToolCallStarted, Tool: agentbridge.ToolRef{Args: map[string]string{"command": strings.Repeat("x", maxDeliveryGroupBytes+1)}}})
	if len(d.queue) != 0 || d.bytes != 0 || d.superseded != 1 {
		t.Fatal("large tool arguments bypassed display bound")
	}
}

func TestDisplayDeliveryKeepsAuthorityBoundaries(t *testing.T) {
	for _, ev := range []agentbridge.Event{
		{Kind: agentbridge.EventToolApprovalNeeded},
		{Kind: agentbridge.EventSessionIdentified, SessionID: "native"},
		{Kind: agentbridge.EventLifecycle, Phase: agentbridge.StateWaitingToolApproval},
		{Kind: agentbridge.EventLifecycle, Phase: agentbridge.StateWaitingUserInput},
		{Kind: agentbridge.EventLifecycle, Phase: agentbridge.StateRunning, ExecutionContext: &assignment.ExecutionContext{}},
		{Kind: agentbridge.EventProgress, NativeHistory: &agentbridge.NativeHistoryMessage{}},
		{Kind: agentbridge.EventProgress, RecoveryContext: &assignment.RecoveryContext{}},
	} {
		if displayDeliveryEvent(ev) {
			t.Fatalf("authority-bearing event moved to display lane: %+v", ev)
		}
	}
}
