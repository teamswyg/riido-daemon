package supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/teamswyg/riido-contracts/assignment"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/bridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
	"github.com/teamswyg/riido-daemon/internal/process"
	"github.com/teamswyg/riido-daemon/internal/workdir"
)

func TestCircuitWaitDoesNotConsumeProviderAttempts(t *testing.T) {
	req := recoveryRequest()
	req.RecoveryPolicy = &assignment.ProviderRecoveryPolicy{MaxAttempts: 3, MaxElapsedSeconds: 10}
	actor, reporter, _, p, scope := startContendedRecovery(t, req, 0)
	waits := 0
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case event := <-reporter.events:
			c := event.RecoveryContext
			if c != nil && c.State == "backoff" && c.Circuit == "open" {
				if c.Attempt != 0 || p.count() != 0 {
					t.Fatalf("circuit wait consumed an unstarted attempt: %+v starts=%d", c, p.count())
				}
				waits++
				// Hold longer than the whole attempt budget, then allow a first start.
				if waits == 4 {
					actor.recovery.Complete(scope, "other-execution", true, time.Now())
				}
			}
		case run := <-p.started:
			if waits < 4 {
				t.Fatalf("provider started while another recovery owned the circuit: waits=%d", waits)
			}
			completeTaskResultProcess(run)
			result := expectTaskResult(t, reporter, "released circuit did not complete")
			if result.Status != agentbridge.ResultCompleted || result.RecoveryContext == nil || result.RecoveryContext.Attempt != 1 || result.RecoveryContext.State != "dispatched" || p.count() != 1 {
				t.Fatalf("first start after contention was retried or marked recovered: %+v recovery=%+v starts=%d", result, result.RecoveryContext, p.count())
			}
			return
		case result := <-reporter.results:
			t.Fatalf("circuit wait exhausted attempts before a provider start: %+v recovery=%+v", result, result.RecoveryContext)
		case <-deadline.C:
			t.Fatal("released circuit never dispatched")
		}
	}
}

func TestCircuitWaitEndsAtElapsedBudgetWithoutProviderAttempt(t *testing.T) {
	req := recoveryRequest()
	req.RecoveryPolicy = &assignment.ProviderRecoveryPolicy{MaxAttempts: 3, MaxElapsedSeconds: 1}
	_, reporter, _, p, _ := startContendedRecovery(t, req, 0)
	result := expectTaskResult(t, reporter, "circuit wait ignored elapsed budget")
	if result.Status != agentbridge.ResultFailed || result.RecoveryContext == nil || result.RecoveryContext.Reason != "deadline_exceeded" || result.RecoveryContext.Attempt != 0 || p.count() != 0 {
		t.Fatalf("wait did not preserve elapsed-only accounting: %+v recovery=%+v starts=%d", result, result.RecoveryContext, p.count())
	}
}

func TestCircuitWaitCancellationNeverStartsProvider(t *testing.T) {
	req := recoveryRequest()
	_, reporter, source, p, _ := startContendedRecovery(t, req, 0)
	for {
		select {
		case event := <-reporter.events:
			if c := event.RecoveryContext; c != nil && c.State == "backoff" && c.Circuit == "open" {
				source.Cancel(req.ID, context.Canceled)
				result := expectTaskResult(t, reporter, "circuit cancellation did not finish")
				if result.Status != agentbridge.ResultCancelled || result.RecoveryContext == nil || result.RecoveryContext.Attempt != 0 || p.count() != 0 {
					t.Fatalf("cancelled wait consumed an attempt or started: %+v recovery=%+v starts=%d", result, result.RecoveryContext, p.count())
				}
				return
			}
		case <-time.After(3 * time.Second):
			t.Fatal("circuit backoff was not reached")
		}
	}
}

func TestCircuitWaitPreservesActualRetryLimit(t *testing.T) {
	req := recoveryRequest()
	req.RecoveryPolicy = &assignment.ProviderRecoveryPolicy{MaxAttempts: 2, MaxElapsedSeconds: 10}
	actor, reporter, _, p, scope := startContendedRecovery(t, req, 10)
	waits := 0
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case event := <-reporter.events:
			if c := event.RecoveryContext; c != nil && c.State == "backoff" && c.Circuit == "open" {
				if c.Attempt != 0 || p.count() != 0 {
					t.Fatalf("waiting spent retry allowance: %+v starts=%d", c, p.count())
				}
				waits++
				if waits == 4 {
					actor.recovery.Complete(scope, "other-execution", true, time.Now())
				}
			}
		case result := <-reporter.results:
			if waits < 4 || result.Status != agentbridge.ResultFailed || result.RecoveryContext == nil || result.RecoveryContext.Reason != "budget_exhausted" || result.RecoveryContext.Attempt != 2 || p.count() != 2 {
				t.Fatalf("actual retry limit changed after contention: %+v recovery=%+v starts=%d waits=%d", result, result.RecoveryContext, p.count(), waits)
			}
			return
		case <-deadline.C:
			t.Fatal("actual provider failures did not exhaust their retry budget")
		}
	}
}

func startContendedRecovery(t *testing.T, req bridge.TaskRequest, failures int) (*Actor, *reporterProbe, *controlplane.MemorySource, *retryStartProcess, string) {
	t.Helper()
	p := &retryStartProcess{failures: failures, started: make(chan *process.FakeRunning, 2)}
	rt, _ := newRecoveryRuntime(t, "fake", "", p)
	status, err := rt.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	capability, found := findCapability(status.Capabilities, string(req.Provider))
	if !found || !capability.Available {
		t.Fatal("fixture provider is not available")
	}
	source := controlplane.NewMemorySource()
	reporter := newReporterProbe()
	reporter.events = make(chan agentbridge.Event, 100)
	actor := startRoutingSupervisor(t, Config{DaemonID: "daemon", Source: source, Reporter: reporter, Runtime: rt, Workdir: workdir.NewFSAdapter(t.TempDir())})
	scope := string(req.Provider) + ":" + capability.CapabilityFingerprint
	past := time.Now().Add(-2 * time.Second)
	actor.recovery.Failure(scope, "other-execution", past)
	actor.recovery.Failure(scope, "other-execution", past)
	if state, wait := actor.recovery.Acquire(scope, "other-execution", time.Now()); state != "half_open" || wait != 0 {
		t.Fatalf("fixture did not reserve recovery verification: %s %v", state, wait)
	}
	source.Enqueue(req)
	return actor, reporter, source, p, scope
}
