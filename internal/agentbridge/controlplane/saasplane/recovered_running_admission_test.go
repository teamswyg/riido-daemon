package saasplane

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	assignmentcontract "github.com/teamswyg/riido-contracts/assignment"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/executionproof"
)

func TestRecoveredRunningAssignmentStartsWithoutReplayingReady(t *testing.T) {
	fake := newFakeAssignmentServer(t)
	a := saasClaimReportAssignment()
	a.State = assignmentcontract.AssignmentRunning
	a.ProviderSessionID = "durable-current-session"
	a.ConfirmationReason = assignmentcontract.ConfirmationAnswerRequired
	fake.activeNext(a.AgentID, a)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/events") {
			// The server intentionally rejects Ready for an already running assignment.
			http.Error(w, "ready acknowledgement belongs to a stopped execution", http.StatusBadRequest)
			return
		}
		fake.handle(w, r)
	}))
	defer server.Close()
	p := newTestPlane(t, server.URL, []AgentBinding{{AgentID: a.AgentID, RuntimeProvider: "codex"}})
	defer p.Close()
	req, err := p.ClaimTask(context.Background(), "daemon-1:codex")
	if err != nil || req == nil {
		t.Fatal("active claim failed", err)
	}
	ctx := executionproof.ContextWithScope(context.Background(), req.LocalExecutionScope)
	if err := p.StartTask(ctx, req.ID); err != nil {
		t.Fatal("authenticated running resume must not replay Ready", err)
	}
	if len(fake.pollRequestsFor(a.AgentID)) != 1 || len(fake.events) != 0 {
		t.Fatal("resume must not poll another assignment or emit a state-changing event")
	}
	current, ok, err := p.assignmentForExecution(ctx, req.ID)
	if err != nil || !ok || current.State != a.State || current.ConfirmationReason != a.ConfirmationReason || req.ResumeSessionID != a.ProviderSessionID {
		t.Fatal("resume changed the current session, state or pending answer", err)
	}
	if _, covered := req.LocalExecutionScope.Tracker().Seal(); covered {
		t.Fatal("restart invented coverage for earlier provider processes")
	}
}
