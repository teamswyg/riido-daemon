package supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/teamswyg/riido-contracts/assignment"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
	"github.com/teamswyg/riido-daemon/internal/process"
	"github.com/teamswyg/riido-daemon/internal/workdir"
)

func TestCircuitWaitDoesNotSpendProviderAttempt(t *testing.T) {
	actor, reporter, _, p, scope := startContendedRecovery(t, 5)
	select {
	case result := <-reporter.results:
		t.Fatalf("circuit wait exhausted attempts without provider admission: %+v", result)
	case <-time.After(1100 * time.Millisecond):
	}
	if p.count() != 0 {
		t.Fatal("provider started while another execution owns the circuit")
	}
	actor.recovery.Complete(scope, "other-execution", true, time.Now())
	running := awaitRecoverySpawn(t, p)
	completeTaskResultProcess(running)
	result := expectTaskResult(t, reporter, "released circuit did not complete")
	if p.count() != 1 || result.Status != agentbridge.ResultCompleted || result.RecoveryContext == nil || result.RecoveryContext.Attempt != 1 {
		t.Fatalf("circuit waiting counted as provider attempts: starts=%d result=%+v recovery=%+v", p.count(), result, result.RecoveryContext)
	}
}

func TestCircuitWaitKeepsElapsedDeadline(t *testing.T) {
	_, reporter, _, p, _ := startContendedRecovery(t, 1)
	result := expectTaskResult(t, reporter, "circuit wait ignored elapsed deadline")
	if result.Status != agentbridge.ResultTimeout || p.count() != 0 || result.RecoveryContext == nil || result.RecoveryContext.Reason != "deadline_exceeded" || result.RecoveryContext.Attempt != 0 {
		t.Fatalf("wait spent attempts or lost timeout outcome: status=%s starts=%d recovery=%+v", result.Status, p.count(), result.RecoveryContext)
	}
}

func TestCircuitWaitCancellationNeverSpawns(t *testing.T) {
	_, reporter, source, p, _ := startContendedRecovery(t, 5)
	// A buffered backoff event can arrive before the cancellation watch is armed.
	select {
	case <-source.watched:
	case <-time.After(supervisorCancellationTestTimeout):
		t.Fatal("circuit cancellation watch was not registered")
	}
	source.Cancel("recover-execution", context.Canceled)
	result := expectTaskResult(t, reporter, "circuit wait ignored cancellation")
	if result.Status != agentbridge.ResultCancelled || p.count() != 0 {
		t.Fatalf("cancelled circuit waiter started provider: result=%+v starts=%d", result, p.count())
	}
}

func startContendedRecovery(t *testing.T, elapsedSeconds int) (*Actor, *reporterProbe, *recoveryCancellationSource, *retryStartProcess, string) {
	t.Helper()
	p := &retryStartProcess{started: make(chan *process.FakeRunning, 1)}
	rt, _ := newRecoveryRuntime(t, "fake", "", p)
	source := &recoveryCancellationSource{MemorySource: controlplane.NewMemorySource(), watched: make(chan struct{})}
	reporter := newReporterProbe()
	reporter.events = make(chan agentbridge.Event, 100)
	actor := startRoutingSupervisor(t, Config{DaemonID: "daemon", Source: source, Reporter: reporter, Runtimes: []*runtimeactor.Actor{rt}, Workdir: workdir.NewFSAdapter(t.TempDir())})
	var scope string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		status, err := rt.Status(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if capability, ok := findCapability(status.Capabilities, "fake"); ok && capability.Available {
			scope = "fake:" + capability.CapabilityFingerprint
			break
		}
		time.Sleep(time.Millisecond)
	}
	if scope == "" {
		t.Fatal("provider capability not ready")
	}
	past := time.Now().Add(-2 * time.Second)
	actor.recovery.Failure(scope, "old-execution", past)
	actor.recovery.Failure(scope, "old-execution", past)
	if state, wait := actor.recovery.Acquire(scope, "other-execution", time.Now()); state != "half_open" || wait != 0 {
		t.Fatalf("failed to retain other execution's half-open circuit: %s %s", state, wait)
	}
	req := recoveryRequest()
	req.RecoveryPolicy = &assignment.ProviderRecoveryPolicy{MaxAttempts: 1, MaxElapsedSeconds: elapsedSeconds}
	source.Enqueue(req)
	for {
		select {
		case event := <-reporter.events:
			if event.RecoveryContext != nil && event.RecoveryContext.State == "backoff" {
				return actor, reporter, source, p, scope
			}
		case <-time.After(3 * time.Second):
			t.Fatal("circuit backoff not observed")
		}
	}
}
