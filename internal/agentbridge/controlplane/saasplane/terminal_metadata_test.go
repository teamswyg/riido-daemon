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

func newTerminalMetadataPlane(t *testing.T, agent AgentBinding) (*fakeAssignmentServer, *Plane) {
	t.Helper()
	// Exercise the claim and completion HTTP handlers without opening a listener.
	fake := &fakeAssignmentServer{
		t:                   t,
		assignmentsByAgent:  map[string][]assignmentcontract.Assignment{},
		assignmentsByID:     map[string]assignmentcontract.Assignment{},
		requestCounts:       map[string]int{},
		pollRequestsByAgent: map[string][]assignmentcontract.PollRequest{},
	}
	plane, err := New(Config{
		BaseURL:    "http://saasplane.invalid",
		DaemonID:   "daemon-1",
		DeviceID:   "device-1",
		Agents:     []AgentBinding{agent},
		HTTPClient: &http.Client{Transport: terminalMetadataTransport{http.HandlerFunc(fake.handle)}},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(plane.Close)
	return fake, plane
}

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
	fake, plane := newTerminalMetadataPlane(t, AgentBinding{AgentID: "orchard-agent", RuntimeProvider: "codex"})
	fake.enqueue(assignmentcontract.Assignment{
		ID:              "asn-blocked",
		TaskID:          "task-blocked",
		AgentID:         "orchard-agent",
		RuntimeProvider: "codex",
		Prompt:          "remove generated files",
		State:           assignmentcontract.AssignmentQueued,
		LeaseToken:      "lease-blocked",
	})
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
	if len(fake.events) != 1 {
		t.Fatalf("expected one terminal event, got %+v", fake.events)
	}
	last := fake.events[0]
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
				Output:           "what should I do first?",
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
				Output:           "what should I do first?",
				ExecutionContext: &assignmentcontract.ExecutionContext{DiagnosticCode: "run_timeout", NextAction: "review_result"},
			},
			state:     assignmentcontract.AssignmentFailed,
			eventType: assignmentcontract.EventAssignmentFailed,
			message:   "what should I do first?",
			category:  "provider_timeout",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agent := AgentBinding{AgentID: "orchard-agent", RuntimeProvider: "codex"}
			fake, plane := newTerminalMetadataPlane(t, agent)
			fake.enqueue(assignmentcontract.Assignment{
				ID: "orchard-assignment", TaskID: "orchard-task", AgentID: agent.AgentID,
				RuntimeProvider: "codex", Prompt: "Review the orchard inventory",
				State: assignmentcontract.AssignmentQueued, LeaseToken: "fictional-lease",
			})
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
