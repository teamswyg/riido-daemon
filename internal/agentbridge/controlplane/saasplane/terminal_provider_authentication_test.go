package saasplane

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	assignmentcontract "github.com/teamswyg/riido-contracts/assignment"
	"github.com/teamswyg/riido-contracts/metadatakeys"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/executionproof"
)

type authenticationResultTransport struct{ handler http.Handler }

func (transport authenticationResultTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	transport.handler.ServeHTTP(recorder, req)
	return recorder.Result(), nil
}

func TestCompleteTaskReportsAuthenticationWithoutChangingExecutionEvidence(t *testing.T) {
	var events []assignmentcontract.AgentEventRequest
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/agents/sample-agent/events" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var event assignmentcontract.AgentEventRequest
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			t.Error(err)
		}
		events = append(events, event)
		if len(events) == 1 {
			// A missing ACK must retain the original terminal payload and lease.
			_, _ = w.Write([]byte(`{`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	})
	plane, err := New(Config{
		BaseURL:    "https://control.example",
		DaemonID:   "sample-daemon",
		Agents:     []AgentBinding{{AgentID: "sample-agent", RuntimeProvider: "claude"}},
		HTTPClient: &http.Client{Transport: authenticationResultTransport{handler}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(plane.Close)
	assignment := assignmentcontract.Assignment{
		ID: "sample-assignment", TaskID: "sample-task", AgentID: "sample-agent", RuntimeProvider: "claude",
		State: assignmentcontract.AssignmentQueued, LeaseToken: "sample-lease", Prompt: "Update the sample widget",
	}
	request, err := plane.claimStartOrActiveAssignment(context.Background(), "sample-runtime", "claude", assignmentcontract.PollResponse{
		Action: assignmentcontract.PollStart, Assignment: &assignment,
	})
	if err != nil || request == nil {
		t.Fatalf("claim: %v", err)
	}
	ctx := executionproof.ContextWithScope(context.Background(), request.LocalExecutionScope)
	result := agentbridge.Result{Status: agentbridge.ResultFailed, Error: "Not logged in\nRun /login"}
	result.ExecutionContext = &assignmentcontract.ExecutionContext{
		WorkspaceKind: "repository_clone", VerificationStatus: "not_run", DiagnosticCode: "provider_failed", NextAction: "check_provider",
	}
	if err := plane.CompleteTask(ctx, request.ID, result); err == nil {
		t.Fatal("missing terminal ACK accepted")
	}
	if _, found, err := plane.assignmentForExecution(ctx, request.ID); err != nil || !found {
		t.Fatal("unacknowledged login failure lost its claim", err)
	}
	binding, err := plane.claimBinding(ctx, request.ID)
	if err != nil || binding == nil || binding.assignment.LeaseToken != assignment.LeaseToken || binding.terminalACK {
		t.Fatal("unacknowledged login failure changed its lease or ACK", err)
	}
	if err := plane.CompleteTask(ctx, request.ID, agentbridge.Result{Status: agentbridge.ResultCompleted, Output: "Different retry input"}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || !reflect.DeepEqual(events[0], events[1]) {
		t.Fatalf("terminal retry changed its original payload: %+v", events)
	}
	event := events[0]
	if event.State != assignmentcontract.AssignmentFailed || event.EventType != assignmentcontract.EventAssignmentFailed ||
		event.Message != result.Error ||
		event.ProviderSessionID != "" || event.AssignmentID != assignment.ID || event.TaskID != assignment.TaskID || event.RuntimeID != "sample-runtime" ||
		event.Metadata[metadatakeys.AssignmentResultStatus.String()] != "failed" ||
		event.Metadata[metadatakeys.AssignmentFailureCategory.String()] != "provider_authentication" ||
		event.Metadata[metadatakeys.AssignmentEventKey.String()] == "" {
		t.Fatalf("authentication terminal contract changed: %+v", event)
	}
	for key, want := range result.ExecutionContext.Metadata() {
		if event.Metadata[key] != want {
			t.Errorf("execution evidence %s=%q want %q", key, event.Metadata[key], want)
		}
	}
	if _, found, err := plane.assignmentForExecution(ctx, request.ID); err != nil || found {
		t.Fatal("acknowledged failure retained general assignment authority", err)
	}
}

func TestAuthenticationGuidanceClassifiesFailureWithoutReplacingNativeReason(t *testing.T) {
	for _, status := range []agentbridge.ResultStatus{agentbridge.ResultFailed, agentbridge.ResultBlocked, agentbridge.ResultCompleted, agentbridge.ResultCancelled, agentbridge.ResultTimeout} {
		result := agentbridge.Result{Status: status, Error: "Request failed", Output: "Run claude auth login before retrying"}
		metadata := terminalResultMetadata(result, result.Error)
		category := metadata[metadatakeys.AssignmentFailureCategory.String()]
		wantAuth := status == agentbridge.ResultFailed || status == agentbridge.ResultBlocked
		if (category == "provider_authentication") != wantAuth || metadata[metadatakeys.AssignmentResultStatus.String()] != string(status) {
			t.Fatalf("status=%s metadata=%+v", status, metadata)
		}
	}
}

func TestAuthenticationClassificationPreservesOtherTerminalOutcomes(t *testing.T) {
	for _, tc := range []struct {
		status  agentbridge.ResultStatus
		message string
		want    string
	}{
		{agentbridge.ResultFailed, "Failed to authenticate", "provider_authentication"},
		{agentbridge.ResultBlocked, "Invalid authentication credentials", "provider_authentication"},
		{agentbridge.ResultFailed, "Run claude auth login before retrying", "provider_authentication"},
		{agentbridge.ResultFailed, "Not logged in", "provider_authentication"},
		{agentbridge.ResultFailed, "401 authentication failed", "provider_authentication"},
		{agentbridge.ResultFailed, "rate limit exceeded", "provider_limit"},
		{agentbridge.ResultFailed, "Compilation failed", "provider_result_failed"},
		{agentbridge.ResultBlocked, "Policy denied the operation", "provider_blocked"},
		{agentbridge.ResultCancelled, "Not logged in", ""},
		{agentbridge.ResultTimeout, "Not logged in", "provider_timeout"},
		{agentbridge.ResultAborted, "Not logged in", "process_aborted"},
		{agentbridge.ResultCompleted, "The example says: not logged in", ""},
	} {
		t.Run(string(tc.status)+"/"+tc.message, func(t *testing.T) {
			if got := terminalFailureCategory(tc.status, tc.message); got != tc.want {
				t.Fatalf("category=%q want %q", got, tc.want)
			}
			if tc.status == agentbridge.ResultFailed || tc.status == agentbridge.ResultBlocked {
				result := agentbridge.Result{Status: tc.status, Error: tc.message}
				state, event := taskCompletionStateAndEvent(result, tc.message)
				if terminalResultNeedsUserInput(result, tc.message) || state != assignmentcontract.AssignmentFailed || event != assignmentcontract.EventAssignmentFailed {
					t.Fatalf("failure became a clarification wait: %s %s", state, event)
				}
			}
		})
	}
}
