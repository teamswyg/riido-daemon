package saasplane

import (
	"context"
	"testing"

	assignmentcontract "github.com/teamswyg/riido-contracts/assignment"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/executionproof"
)

func TestRecoveredRunningAdmissionRejectsChangedAuthority(t *testing.T) {
	for _, change := range []string{"cancel", "server_terminal", "scope", "lease", "runtime", "provider", "agent", "task", "component", "session", "missing_session", "cancelling", "failed"} {
		t.Run(change, func(t *testing.T) {
			fake := newFakeAssignmentServer(t)
			p := newTestPlane(t, fake.URL(), []AgentBinding{{AgentID: "jykim1", RuntimeProvider: "codex"}})
			defer p.Close()
			a := saasClaimReportAssignment()
			a.State = assignmentcontract.AssignmentRunning
			a.ProviderSessionID = "durable-session"
			req, err := p.claimStartOrActiveAssignment(context.Background(), "runtime", "codex", assignmentcontract.PollResponse{Action: assignmentcontract.PollActive, Assignment: &a})
			if err != nil || req == nil {
				t.Fatal("claim failed", err)
			}
			ctx, cancel := context.WithCancel(executionproof.ContextWithScope(context.Background(), req.LocalExecutionScope))
			defer cancel()
			if change == "cancel" {
				cancel()
			}
			if err := p.withState(context.Background(), func(s *planeState) {
				current := s.assignmentsByExecution[req.ID]
				switch change {
				case "server_terminal":
					req.LocalExecutionScope.Source().(*executionClaimBinding).serverTerminal.Store(true)
				case "scope":
					s.executionScopes[req.ID] = executionproof.NewScope(false, nil)
				case "lease":
					current.LeaseToken = "replacement-lease"
				case "runtime":
					s.runtimeIDsByExecution[req.ID] = "replacement-runtime"
				case "provider":
					current.RuntimeProvider = "claude"
				case "agent":
					current.AgentID = "other-agent"
				case "task":
					current.TaskID = "other-task"
				case "component":
					current.ComponentID = "other-component"
				case "session":
					current.ProviderSessionID = "foreign-session"
				case "missing_session":
					current.ProviderSessionID, current.ResumeSessionID = "", ""
				case "cancelling":
					current.State = assignmentcontract.AssignmentCancelling
				case "failed":
					current.State = assignmentcontract.AssignmentFailed
				}
				s.assignmentsByExecution[req.ID] = current
			}); err != nil {
				t.Fatal(err)
			}
			if err := p.StartTask(ctx, req.ID); err == nil {
				t.Fatal("changed authority admitted")
			}
			if len(fake.events) != 0 {
				t.Fatal("invalid resume must not fall back to a state-changing Ready")
			}
		})
	}
}

func TestNonRecoveredClaimsStillRequireReady(t *testing.T) {
	for _, name := range []string{"fresh_with_session", "active_leased", "active_ready", "saved_running"} {
		t.Run(name, func(t *testing.T) {
			fake := newFakeAssignmentServer(t)
			p := newTestPlane(t, fake.URL(), []AgentBinding{{AgentID: "jykim1", RuntimeProvider: "codex"}})
			defer p.Close()
			a := saasClaimReportAssignment()
			a.ProviderSessionID = "durable-session"
			a.State = assignmentcontract.AssignmentLeased
			action := assignmentcontract.PollActive
			if name == "fresh_with_session" {
				action = assignmentcontract.PollStart
			} else if name == "active_ready" {
				a.State = assignmentcontract.AssignmentReady
			}
			ctx := context.Background()
			if name == "saved_running" {
				a.State = assignmentcontract.AssignmentRunning
				if err := p.saveAssignmentRuntime(ctx, a, "runtime"); err != nil {
					t.Fatal(err)
				}
			} else {
				req, err := p.claimStartOrActiveAssignment(ctx, "runtime", "codex", assignmentcontract.PollResponse{Action: action, Assignment: &a})
				if err != nil || req == nil {
					t.Fatal("claim failed", err)
				}
				ctx = executionproof.ContextWithScope(ctx, req.LocalExecutionScope)
			}
			fake.assignmentsByID[a.ID] = a
			if err := p.StartTask(ctx, assignmentExecutionID(a)); err != nil {
				t.Fatal(err)
			}
			if len(fake.events) != 1 || fake.events[0].EventType != assignmentcontract.EventAssignmentReady {
				t.Fatal("claim bypassed original Ready gate")
			}
		})
	}
}
