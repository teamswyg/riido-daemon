package supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestCompletionBypassesBlockedStructuredActivity(t *testing.T) {
	for _, kind := range []agentbridge.EventKind{agentbridge.EventToolCallStarted, agentbridge.EventToolCallCompleted, agentbridge.EventToolCallFailed, agentbridge.EventLifecycle} {
		t.Run(string(kind), func(t *testing.T) {
			ev := agentbridge.Event{Kind: kind, Tool: agentbridge.ToolRef{ID: "tool-1", Name: "Bash"}}
			if kind == agentbridge.EventLifecycle {
				ev = agentbridge.Event{Kind: kind, Phase: agentbridge.StateToolRunning}
			}
			reporter, child, _ := startBlockedStructuredRun(t, ev, 5*time.Second)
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

func TestBlockedStructuredActivityKeepsTimeoutAndCancellation(t *testing.T) {
	for _, mode := range []string{"timeout", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ev := agentbridge.Event{Kind: agentbridge.EventToolCallStarted, Tool: agentbridge.ToolRef{ID: "tool-1", Name: "Bash"}}
			reporter, _, source := startBlockedStructuredRun(t, ev, 750*time.Millisecond)
			want := agentbridge.ResultTimeout
			if mode == "cancel" {
				want = agentbridge.ResultCancelled
				source.Cancel("t-1", context.Canceled)
			}
			select {
			case result := <-reporter.results:
				if result.Status != want {
					t.Fatalf("terminal status=%s want=%s", result.Status, want)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("structured activity blocked timeout or cancellation")
			}
		})
	}
}
