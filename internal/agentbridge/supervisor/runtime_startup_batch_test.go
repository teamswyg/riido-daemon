package supervisor

import (
	"context"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
	"github.com/teamswyg/riido-daemon/internal/process"
	"github.com/teamswyg/riido-daemon/internal/workdir"
)

type startupBatchSource struct {
	*runtimeRoutingSource
	batches [][]controlplane.RuntimeRegistration
}

func (s *startupBatchSource) RegisterRuntimeBatch(_ context.Context, registrations []controlplane.RuntimeRegistration) error {
	s.batches = append(s.batches, registrations)
	return nil
}

func TestSupervisorRegistersAllProvidersTogether(t *testing.T) {
	source := &startupBatchSource{runtimeRoutingSource: newRuntimeRoutingSource(nil)}
	runtimes := []*runtimeactor.Actor{startNamedRuntime(t, process.NewFake(), "rt-claude", "claude"), startNamedRuntime(t, process.NewFake(), "rt-codex", "codex")}
	startRoutingSupervisor(t, Config{DaemonID: "daemon", Runtimes: runtimes, Source: source, Reporter: newReporterProbe(), Workdir: workdir.NewFSAdapter(t.TempDir())})
	if len(source.registered) != 0 || len(source.batches) != 1 || len(source.batches[0]) != 2 || source.batches[0][0].RuntimeID != "rt-claude" || source.batches[0][1].RuntimeID != "rt-codex" {
		t.Fatalf("partial registrations=%d batches=%d", len(source.registered), len(source.batches))
	}
}
