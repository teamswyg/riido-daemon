package main

import (
	"context"
	"encoding/json"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/bridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/supervisor"
	"github.com/teamswyg/riido-daemon/internal/process"
	"github.com/teamswyg/riido-daemon/internal/provider/codex"
)

// Retain the daemon's real Codex adapter, substituting only CLI detection.
type silentCodexAdapter struct{ bridgeCodexAdapter }

func (silentCodexAdapter) Detect(context.Context, agentbridge.DetectEnv) (agentbridge.DetectResult, error) {
	return codex.ExecutableCapability("fixture-codex"), nil
}

type silentCodexSource struct {
	*controlplane.MemorySource
	activeHeartbeats atomic.Int32
	idleHeartbeats   atomic.Int32
}

func (s *silentCodexSource) Heartbeat(ctx context.Context, hb controlplane.RuntimeHeartbeat) error {
	if err := s.MemorySource.Heartbeat(ctx, hb); err != nil {
		return err
	}
	if hb.RuntimeID == "quiet-runtime" {
		if hb.SlotsInUse == 1 && slices.Equal(hb.RunningTaskIDs, []string{"quiet-run"}) {
			s.activeHeartbeats.Add(1)
		}
		if hb.SlotsInUse == 0 && len(hb.RunningTaskIDs) == 0 {
			s.idleHeartbeats.Add(1)
		}
	}
	return nil
}

type silentCodexCompletion struct {
	taskID string
	result agentbridge.Result
}

type silentCodexReporter struct {
	*controlplane.MemoryReporter
	completed chan silentCodexCompletion
}

func (r *silentCodexReporter) CompleteTask(ctx context.Context, taskID string, res agentbridge.Result) error {
	if err := r.MemoryReporter.CompleteTask(ctx, taskID, res); err != nil {
		return err
	}
	r.completed <- silentCodexCompletion{taskID: taskID, result: res}
	return nil
}

func startSilentCodexDaemon(t *testing.T) (*runtimeactor.Actor, *silentCodexSource, *silentCodexReporter, *process.FakeRunning, time.Duration) {
	t.Helper()
	hard, idle, err := loadRunLimits(func(string) string { return "" })
	if err != nil || hard != 30*time.Minute || idle != 3*time.Minute {
		t.Fatalf("unexpected daemon limits: hard=%s idle=%s err=%v", hard, idle, err)
	}
	child := process.NewFakeRunning()
	rt, err := runtimeactor.New(runtimeactor.Config{
		RuntimeID:     "quiet-runtime",
		Adapters:      []agentbridge.Adapter{silentCodexAdapter{}},
		Process:       &process.Fake{NextRunning: child},
		MaxConcurrent: 1,
		HardTimeout:   hard,
		SemanticIdle:  idle,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := rt.Stop(ctx); err != nil {
			t.Errorf("runtime stop: %v", err)
		}
	})
	source := &silentCodexSource{MemorySource: controlplane.NewMemorySource()}
	source.Enqueue(bridge.TaskRequest{ID: "quiet-run", Provider: "codex", Prompt: "Summarize the sample note.", AllowExperimentalRuntime: true})
	reporter := &silentCodexReporter{MemoryReporter: controlplane.NewMemoryReporter(), completed: make(chan silentCodexCompletion, 4)}
	actor, err := supervisor.New(supervisor.Config{
		DaemonID:           "quiet-daemon",
		RiidoDaemonVersion: "test",
		Runtime:            rt,
		Source:             source,
		Reporter:           reporter,
		PollEvery:          time.Second,
		HeartbeatEvery:     250 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := actor.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := actor.Stop(ctx); err != nil {
			t.Errorf("supervisor stop: %v", err)
		}
	})
	return rt, source, reporter, child, idle
}

type silentCodexRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		ThreadID     string `json:"threadId"`
		IncludeTurns bool   `json:"includeTurns"`
	} `json:"params"`
}

func receiveSilentCodexRequest(t *testing.T, child *process.FakeRunning, method string, timeout time.Duration) silentCodexRequest {
	t.Helper()
	select {
	case wire := <-child.StdinRecv():
		var request silentCodexRequest
		if err := json.Unmarshal(wire, &request); err != nil || request.Method != method {
			t.Fatalf("expected %s request, got %s (%v)", method, wire, err)
		}
		return request
	case <-time.After(timeout):
		t.Fatalf("missing %s request", method)
		return silentCodexRequest{}
	}
}

func emitSilentCodexReply(t *testing.T, child *process.FakeRunning, id json.RawMessage, result map[string]any) {
	t.Helper()
	wire, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	if err != nil {
		t.Fatal(err)
	}
	child.EmitStdout(append(wire, '\n'))
}

func completeSilentCodexHandshake(t *testing.T, child *process.FakeRunning) {
	t.Helper()
	for _, method := range []string{"initialize", "initialized", "thread/start", "turn/start"} {
		request := receiveSilentCodexRequest(t, child, method, 5*time.Second)
		result := map[string]any{}
		switch method {
		case "initialized":
			continue
		case "thread/start":
			result["thread"] = map[string]any{"id": "quiet-thread"}
		case "turn/start":
			result["turn"] = map[string]any{"id": "quiet-turn", "status": "inProgress"}
		}
		emitSilentCodexReply(t, child, request.ID, result)
	}
}
