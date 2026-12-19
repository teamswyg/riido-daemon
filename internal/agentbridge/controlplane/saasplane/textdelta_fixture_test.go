package saasplane

import (
	"context"
	"net/http"
	"testing"

	assignmentcontract "github.com/teamswyg/riido-contracts/assignment"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/bridge"
)

func newTextDeltaFixture(t *testing.T) (*fakeAssignmentServer, *Plane, *bridge.TaskRequest) {
	t.Helper()
	fake := newFakeAssignmentState(t)
	fake.enqueue(textDeltaAssignment())

	plane, err := New(Config{
		BaseURL:    "http://assignments.invalid",
		DaemonID:   "daemon-1",
		DeviceID:   "device-1",
		Agents:     []AgentBinding{textDeltaAgentBinding()},
		HTTPClient: &http.Client{Transport: fakeAssignmentTransport{fake: fake}},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(plane.Close)

	req, err := plane.ClaimTask(context.Background(), "daemon-1:codex")
	if err != nil {
		t.Fatalf("ClaimTask: %v", err)
	}
	if req == nil {
		t.Fatal("ClaimTask returned no assignment")
	}
	return fake, plane, req
}

func textDeltaAssignment() assignmentcontract.Assignment {
	return assignmentcontract.Assignment{
		ID:              "asn-1",
		TaskID:          "task-a",
		ComponentID:     "component-1",
		AgentID:         "agent-example",
		RuntimeProvider: "codex",
		Prompt:          "ship it",
		State:           assignmentcontract.AssignmentQueued,
		LeaseToken:      "lease-1",
	}
}

func textDeltaAgentBinding() AgentBinding {
	return AgentBinding{AgentID: "agent-example", RuntimeProvider: "codex"}
}

func reportTextDeltas(t *testing.T, plane *Plane, executionID string, deltas ...string) {
	t.Helper()
	for _, delta := range deltas {
		if err := plane.ReportEvent(context.Background(), executionID, agentbridge.Event{
			Kind: agentbridge.EventTextDelta,
			Text: delta,
		}); err != nil {
			t.Fatalf("ReportEvent text delta: %v", err)
		}
	}
}
