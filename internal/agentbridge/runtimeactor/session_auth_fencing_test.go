package runtimeactor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-contracts/hostintegration"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/bridge"
)

func TestSessionAuthFailureFencesOtherRunningSessions(t *testing.T) {
	detected := availableDetectResult("1.0.0")
	detected.HealthStatus = hostintegration.ProviderHealthUnknown
	detected.DiagnosticCode = hostintegration.ProviderDiagnosticAuthProbeFailed
	adapter := &stubAdapter{name: "gemini", detected: detected}
	actor, proc := startActor(t, Config{Adapters: []agentbridge.Adapter{adapter}, CapabilityRefreshEvery: -1})
	first, err := actor.Submit(context.Background(), bridge.TaskRequest{ID: "auth-failure", Provider: "gemini"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := actor.Submit(context.Background(), bridge.TaskRequest{ID: "same-runtime", Provider: "gemini"})
	if err != nil {
		t.Fatal(err)
	}
	waitForRunning(t, proc, 1, time.Second)
	first.session.TerminateWithContext(context.Background(), agentbridge.Result{Status: agentbridge.ResultFailed, Error: "gemini provider login is required (ACP authentication required)"})
	result := expectTaskResult(t, second.Result(), "session-observed authentication failure did not fence peer session")
	if result.Status != agentbridge.ResultBlocked || !strings.Contains(result.Error, "authentication required") {
		t.Fatalf("peer authentication result = %+v", result)
	}
	if err := actor.RefreshCapability(context.Background(), "gemini"); err != nil {
		t.Fatal(err)
	}
	if _, err := actor.Submit(context.Background(), bridge.TaskRequest{ID: "after-refresh", Provider: "gemini"}); !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("refresh admitted unauthenticated work: %v", err)
	}
}
