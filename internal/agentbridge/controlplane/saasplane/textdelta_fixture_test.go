package saasplane

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	assignmentcontract "github.com/teamswyg/riido-contracts/assignment"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/bridge"
)

func newTextDeltaFixture(t *testing.T) (*fakeAssignmentServer, *Plane, *bridge.TaskRequest) {
	t.Helper()
	fake := newFakeAssignmentHandler(t)
	fake.enqueue(textDeltaAssignment())

	plane, err := New(Config{
		BaseURL:    "http://assignment.test",
		DaemonID:   "daemon-1",
		DeviceID:   "device-1",
		Agents:     []AgentBinding{textDeltaAgentBinding()},
		HTTPClient: &http.Client{Transport: textDeltaHandlerTransport{http.HandlerFunc(fake.handle)}},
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

type textDeltaHandlerTransport struct {
	handler http.Handler
}

func (transport textDeltaHandlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	response := httptest.NewRecorder()
	transport.handler.ServeHTTP(response, req)
	return response.Result(), nil
}

func textDeltaAssignment() assignmentcontract.Assignment {
	return assignmentcontract.Assignment{
		ID:              "asn-1",
		TaskID:          "task-a",
		ComponentID:     "component-1",
		AgentID:         "agent-writer",
		RuntimeProvider: "codex",
		Prompt:          "ship it",
		State:           assignmentcontract.AssignmentQueued,
		LeaseToken:      "lease-1",
	}
}

func textDeltaAgentBinding() AgentBinding {
	return AgentBinding{AgentID: "agent-writer", RuntimeProvider: "codex"}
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
