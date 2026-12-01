package runtimeactor

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/bridge"
)

func TestRuntimeActorAdvertisesEffectiveExecutionBudget(t *testing.T) {
	for _, tc := range []struct {
		name     string
		fallback time.Duration
		override time.Duration
		want     string
	}{
		{"daemon default", 30 * time.Minute, 0, "30m0s"},
		{"task override", 30 * time.Minute, 5 * time.Minute, "5m0s"},
		{"task limit without default", 0, time.Minute, "1m0s"},
		{"disabled", 0, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := make(chan agentbridge.StartRequest, 1)
			a, p := startActor(t, Config{
				Adapters:    []agentbridge.Adapter{detectedOpenClawAdapter("openclaw", requests)},
				HardTimeout: tc.fallback,
			})
			h, err := a.Submit(context.Background(), bridge.TaskRequest{
				ID: "budget-task", Provider: "openclaw", Prompt: "Verify the fix.",
				SystemPrompt: "Keep existing permissions.", Timeout: tc.override,
			})
			if err != nil {
				t.Fatal(err)
			}
			running := waitForRunning(t, p, 0, time.Second)
			var request agentbridge.StartRequest
			select {
			case request = <-requests:
			case <-time.After(time.Second):
				t.Fatal("provider request missing")
			}
			if request.SystemPrompt != "Keep existing permissions." || !strings.HasPrefix(request.Prompt, "Verify the fix.") {
				t.Fatal("original task or permission instructions changed")
			}
			if tc.want == "" {
				if request.Prompt != "Verify the fix." {
					t.Fatalf("disabled limit added guidance: %q", request.Prompt)
				}
			} else {
				for _, want := range []string{"Maximum active runtime: " + tc.want, "already authorized", "partial results", "not a live remaining-time counter", "session-owned", "terminal result", "durable external job"} {
					if !strings.Contains(request.Prompt, want) {
						t.Errorf("provider did not receive %q", want)
					}
				}
			}
			emitCompletedOutput(running)
			expectTaskStatus(t, h.Result(), agentbridge.ResultCompleted, "no result")
		})
	}
}

func TestRuntimeActorBudgetGuidanceDoesNotExtendHardTimeout(t *testing.T) {
	requests := make(chan agentbridge.StartRequest, 1)
	a, p := startActor(t, Config{
		Adapters:    []agentbridge.Adapter{detectedOpenClawAdapter("openclaw", requests)},
		HardTimeout: time.Minute,
	})
	h, err := a.Submit(context.Background(), bridge.TaskRequest{
		ID: "deadline-task", Provider: "openclaw", Prompt: "Keep working.", Timeout: 100 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForRunning(t, p, 0, time.Second)
	request := <-requests
	if !strings.Contains(request.Prompt, "Maximum active runtime: 100ms") {
		t.Error("effective task deadline was not advertised")
	}
	expectTaskStatus(t, h.Result(), agentbridge.ResultTimeout, "hard timeout was extended")
}
