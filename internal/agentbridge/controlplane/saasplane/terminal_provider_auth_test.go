package saasplane

import (
	"context"
	"net/http"
	"testing"

	assignmentcontract "github.com/teamswyg/riido-contracts/assignment"
	"github.com/teamswyg/riido-contracts/metadatakeys"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestProviderLoginCompletionOmitsResumableSession(t *testing.T) {
	// Served in memory so this regression needs no listener.
	fake := newInMemoryFakeAssignmentServer(t)
	fake.enqueue(assignmentcontract.Assignment{
		ID:              "asn-login",
		TaskID:          "task-login",
		AgentID:         "agent-writer",
		RuntimeProvider: "claude",
		State:           assignmentcontract.AssignmentQueued,
		LeaseToken:      "lease-login",
	})
	plane := newInMemoryTestPlane(t, fake, []AgentBinding{{AgentID: "agent-writer", RuntimeProvider: "claude"}})
	defer plane.Close()

	req, err := plane.ClaimTask(context.Background(), "daemon-1:claude")
	if err != nil {
		t.Fatalf("ClaimTask: %v", err)
	}
	if err := plane.CompleteTask(context.Background(), req.ID, agentbridge.Result{
		Status:               agentbridge.ResultFailed,
		Error:                "sign in to the provider again",
		ProviderAuthRequired: true,
	}); err != nil {
		t.Fatalf("CompleteTask: %v", err)
	}

	last := fake.events[len(fake.events)-1]
	if got := last.Metadata[metadatakeys.AssignmentFailureCategory.String()]; got != providerAuthFailureCategory {
		t.Fatalf("failure category metadata = %q, want %q; event=%+v", got, providerAuthFailureCategory, last)
	}
	if last.ProviderSessionID != "" {
		t.Fatalf("login failure reported a resumable provider session %q", last.ProviderSessionID)
	}
}

func TestTerminalMetadataProviderAuthOnlyForFailures(t *testing.T) {
	for _, test := range []struct {
		status agentbridge.ResultStatus
		want   string
	}{
		{agentbridge.ResultFailed, providerAuthFailureCategory},
		{agentbridge.ResultBlocked, providerAuthFailureCategory},
		{agentbridge.ResultCancelled, ""},
	} {
		metadata := terminalResultMetadata(agentbridge.Result{Status: test.status, Error: "sign in again", ProviderAuthRequired: true}, "sign in again")
		if got := metadata[metadatakeys.AssignmentFailureCategory.String()]; got != test.want {
			t.Fatalf("%s: failure category = %q, want %q", test.status, got, test.want)
		}
	}
}

// newInMemoryFakeAssignmentServer builds the fake control plane without a
// listener; pair it with newInMemoryTestPlane.
func newInMemoryFakeAssignmentServer(t *testing.T) *fakeAssignmentServer {
	t.Helper()
	return &fakeAssignmentServer{
		t:                    t,
		assignmentsByAgent:   map[string][]assignmentcontract.Assignment{},
		assignmentsByID:      map[string]assignmentcontract.Assignment{},
		activeByAgent:        map[string]assignmentcontract.Assignment{},
		cancelByAgent:        map[string]assignmentcontract.Assignment{},
		staleHeartbeatIDs:    map[string]bool{},
		requestCounts:        map[string]int{},
		transientFailures:    map[string]int{},
		transientStatuses:    map[string]int{},
		bindingsAfterFailure: map[string][]assignmentcontract.AgentRuntimeBinding{},
		pollRequestsByAgent:  map[string][]assignmentcontract.PollRequest{},
	}
}

// newInMemoryTestPlane serves plane requests directly from the fake handler.
func newInMemoryTestPlane(t *testing.T, fake *fakeAssignmentServer, agents []AgentBinding) *Plane {
	t.Helper()
	plane, err := New(Config{
		BaseURL:    "http://saasplane.invalid",
		DaemonID:   "daemon-1",
		DeviceID:   "device-1",
		Agents:     agents,
		HTTPClient: &http.Client{Transport: staleCandidateHandlerTransport{http.HandlerFunc(fake.handle)}},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return plane
}
