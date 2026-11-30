package saasplane

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	assignmentcontract "github.com/teamswyg/riido-contracts/assignment"
	"github.com/teamswyg/riido-contracts/metadatakeys"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func newTerminalMetadataPlane(t *testing.T, fake *fakeAssignmentServer, agents []AgentBinding) *Plane {
	t.Helper()
	plane, err := New(Config{
		BaseURL:  "http://assignment.invalid",
		DaemonID: "daemon-1",
		DeviceID: "device-1",
		Agents:   agents,
		HTTPClient: &http.Client{
			Transport: terminalMetadataTransport{handler: http.HandlerFunc(fake.handle)},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return plane
}

// Exercise request encoding, routing and response decoding without a TCP listener.
type terminalMetadataTransport struct {
	handler http.Handler
}

func (transport terminalMetadataTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	recorder := httptest.NewRecorder()
	transport.handler.ServeHTTP(recorder, req)
	return recorder.Result(), nil
}

func TestPlaneCompleteTaskReportsBlockedFailureMetadata(t *testing.T) {
	fake := newFakeAssignmentFixture(t)
	fake.enqueue(assignmentcontract.Assignment{
		ID:              "asn-blocked",
		TaskID:          "task-blocked",
		AgentID:         "orchard-agent",
		RuntimeProvider: "codex",
		Prompt:          "remove generated files",
		State:           assignmentcontract.AssignmentQueued,
		LeaseToken:      "lease-blocked",
	})
	plane := newTerminalMetadataPlane(t, fake, []AgentBinding{{AgentID: "orchard-agent", RuntimeProvider: "codex"}})
	defer plane.Close()

	req, err := plane.ClaimTask(context.Background(), "daemon-1:codex")
	if err != nil {
		t.Fatalf("ClaimTask: %v", err)
	}
	if req == nil {
		t.Fatal("ClaimTask returned no assignment")
	}
	if err := plane.CompleteTask(context.Background(), req.ID, agentbridge.Result{
		Status: agentbridge.ResultBlocked,
		Error:  "approval_timeout: no headless approval path",
	}); err != nil {
		t.Fatalf("CompleteTask: %v", err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	last := fake.events[len(fake.events)-1]
	if last.EventType != assignmentcontract.EventAssignmentFailed ||
		last.State != assignmentcontract.AssignmentFailed ||
		last.Message != "approval_timeout: no headless approval path" {
		t.Fatalf("blocked terminal event = %+v", last)
	}
	if got := last.Metadata[metadatakeys.AssignmentResultStatus.String()]; got != string(agentbridge.ResultBlocked) {
		t.Fatalf("result status metadata = %q", got)
	}
	if got := last.Metadata[metadatakeys.AssignmentFailureCategory.String()]; got != "provider_blocked" {
		t.Fatalf("failure category metadata = %q", got)
	}
	if got := last.Metadata[metadatakeys.AssignmentEventKey.String()]; got == "" {
		t.Fatalf("assignment event key metadata missing: %+v", last.Metadata)
	}
}

func TestPlaneCompleteTaskPreservesIdleRecoveryOutcome(t *testing.T) {
	for _, tc := range []struct {
		name      string
		result    agentbridge.Result
		state     assignmentcontract.AssignmentState
		eventType string
		message   string
		category  string
	}{
		{
			name: "completed",
			result: agentbridge.Result{
				Status:           agentbridge.ResultCompleted,
				SessionID:        "orchard-session",
				Output:           "Inventory reviewed",
				ExecutionContext: &assignmentcontract.ExecutionContext{DiagnosticCode: "none", NextAction: "none"},
			},
			state:     assignmentcontract.AssignmentCompleted,
			eventType: assignmentcontract.EventAssignmentCompleted,
			message:   "Inventory reviewed",
		},
		{
			name: "idle timeout",
			result: agentbridge.Result{
				Status:           agentbridge.ResultTimeout,
				SessionID:        "orchard-session",
				Error:            "semantic idle timeout",
				Output:           "which task should I start?",
				ExecutionContext: &assignmentcontract.ExecutionContext{DiagnosticCode: "run_timeout", NextAction: "review_result"},
			},
			state:     assignmentcontract.AssignmentFailed,
			eventType: assignmentcontract.EventAssignmentFailed,
			message:   "semantic idle timeout",
			category:  "provider_timeout",
		},
		{
			name: "timeout with partial clarification",
			result: agentbridge.Result{
				Status:           agentbridge.ResultTimeout,
				SessionID:        "orchard-session",
				Output:           "which task should I start?",
				ExecutionContext: &assignmentcontract.ExecutionContext{DiagnosticCode: "run_timeout", NextAction: "review_result"},
			},
			state:     assignmentcontract.AssignmentFailed,
			eventType: assignmentcontract.EventAssignmentFailed,
			message:   "which task should I start?",
			category:  "provider_timeout",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeAssignmentFixture(t)
			agent := AgentBinding{AgentID: "orchard-agent", RuntimeProvider: "codex"}
			fake.enqueue(assignmentcontract.Assignment{
				ID: "orchard-assignment", TaskID: "orchard-task", AgentID: agent.AgentID,
				RuntimeProvider: "codex", Prompt: "Review the orchard inventory",
				State: assignmentcontract.AssignmentQueued, LeaseToken: "fictional-lease",
			})
			plane := newTerminalMetadataPlane(t, fake, []AgentBinding{agent})
			defer plane.Close()
			req, err := plane.ClaimTask(t.Context(), RuntimeIDForAgent("daemon-1", agent))
			if err != nil {
				t.Fatalf("ClaimTask: %v", err)
			}
			if req == nil {
				t.Fatal("ClaimTask returned no assignment")
			}
			if err := plane.CompleteTask(t.Context(), req.ID, tc.result); err != nil {
				t.Fatal(err)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if len(fake.events) != 1 {
				t.Fatalf("expected one terminal event, got %+v", fake.events)
			}
			ev := fake.events[0]
			if ev.AssignmentID != "orchard-assignment" || ev.TaskID != "orchard-task" || ev.ProviderSessionID != "orchard-session" || ev.State != tc.state || ev.EventType != tc.eventType || ev.Message != tc.message {
				t.Fatalf("terminal result changed: %+v", ev)
			}
			if ev.Metadata[metadatakeys.AssignmentResultStatus.String()] != string(tc.result.Status) || ev.Metadata[metadatakeys.AssignmentFailureCategory.String()] != tc.category || ev.Metadata[metadatakeys.AssignmentEventKey.String()] == "" {
				t.Fatalf("terminal result metadata changed: %+v", ev.Metadata)
			}
			if ev.Metadata[assignmentcontract.ExecutionDiagnosticKey] != tc.result.ExecutionContext.DiagnosticCode || ev.Metadata[assignmentcontract.ExecutionNextActionKey] != tc.result.ExecutionContext.NextAction {
				t.Fatalf("execution diagnostics changed: %+v", ev.Metadata)
			}
		})
	}
}
