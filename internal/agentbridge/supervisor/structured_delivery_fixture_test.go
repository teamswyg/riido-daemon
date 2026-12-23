package supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
	"github.com/teamswyg/riido-daemon/internal/process"
)

type structuredDeliveryAdapter struct {
	stubAdapter
	event agentbridge.Event
}

func (a *structuredDeliveryAdapter) Translate(raw agentbridge.RawEvent) ([]agentbridge.Event, []agentbridge.Command, error) {
	if raw.Type == "event" {
		return []agentbridge.Event{a.event}, nil, nil
	}
	return a.stubAdapter.Translate(raw)
}

type blockedStructuredReporter struct {
	*reporterProbe
	event   agentbridge.Event
	entered chan struct{}
	release chan struct{}
}

func (r *blockedStructuredReporter) ReportEvent(ctx context.Context, id string, ev agentbridge.Event) error {
	if ev.Kind == r.event.Kind && ev.Phase == r.event.Phase && ev.ExecutionContext == nil {
		select {
		case <-r.entered:
		default:
			close(r.entered)
		}
		select {
		case <-r.release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return r.reporterProbe.ReportEvent(ctx, id, ev)
}

func startBlockedStructuredRun(t *testing.T, ev agentbridge.Event, timeout time.Duration) (*blockedStructuredReporter, *process.FakeRunning, *recoveryCancellationSource) {
	t.Helper()
	reporter := &blockedStructuredReporter{reporterProbe: newReporterProbe(), event: ev, entered: make(chan struct{}), release: make(chan struct{})}
	child := process.NewFakeRunning()
	rt := startRuntimeWithAdapter(t, &process.Fake{NextRunning: child}, "rt-local", &structuredDeliveryAdapter{stubAdapter: stubAdapter{name: "fake"}, event: ev})
	source := &recoveryCancellationSource{MemorySource: controlplane.NewMemorySource(), watched: make(chan struct{})}
	req := taskResultRequest()
	req.Timeout = timeout
	source.Enqueue(req)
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
	select {
	case <-source.watched:
	case <-time.After(time.Second):
		t.Fatal("cancellation watch not registered")
	}
	child.EmitStdout([]byte("event"))
	select {
	case <-reporter.entered:
	case <-time.After(time.Second):
		t.Fatal("structured report not started")
	}
	return reporter, child, source
}
