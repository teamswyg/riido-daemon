package supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
	"github.com/teamswyg/riido-daemon/internal/process"
)

func TestCompletionBypassesBlockedStructuredActivity(t *testing.T) {
	for _, kind := range []agentbridge.EventKind{agentbridge.EventToolCallStarted, agentbridge.EventToolCallCompleted, agentbridge.EventToolCallFailed, agentbridge.EventLifecycle} {
		t.Run(string(kind), func(t *testing.T) {
			ev := agentbridge.Event{Kind: kind, Tool: agentbridge.ToolRef{ID: "tool-1", Name: "Bash"}}
			if kind == agentbridge.EventLifecycle {
				ev = agentbridge.Event{Kind: kind, Phase: agentbridge.StateToolRunning}
			}
			reporter := &blockedStructuredReporter{reporterProbe: newReporterProbe(), event: ev, entered: make(chan struct{}), release: make(chan struct{})}
			child := process.NewFakeRunning()
			rt := startRuntimeWithAdapter(t, &process.Fake{NextRunning: child}, "rt-local", &structuredDeliveryAdapter{stubAdapter: stubAdapter{name: "fake"}, event: ev})
			source := controlplane.NewMemorySource()
			source.Enqueue(taskResultRequest())
			a, err := New(Config{DaemonID: "daemon-1", RiidoDaemonVersion: testRiidoDaemonVersion, Runtime: rt, Source: source, Reporter: reporter, PollEvery: time.Millisecond, HeartbeatEvery: time.Hour})
			if err != nil {
				t.Fatal(err)
			}
			if err = a.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				close(reporter.release)
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				_ = a.Stop(ctx)
			})
			expectTaskResultStarted(t, reporter.reporterProbe, "t-1")
			expectTaskResultRunningEvent(t, reporter.reporterProbe)
			child.EmitStdout([]byte("event"))
			select {
			case <-reporter.entered:
			case <-time.After(time.Second):
				t.Fatal("structured report not started")
			}
			child.EmitStdout([]byte("done"))
			select {
			case res := <-reporter.results:
				if res.Status != agentbridge.ResultCompleted || res.Output != "done" {
					t.Fatalf("corrupted result: %+v", res)
				}
			case <-time.After(time.Second):
				t.Fatal("provider finished but terminal result is stuck behind structured activity reporting")
			}
		})
	}
}
