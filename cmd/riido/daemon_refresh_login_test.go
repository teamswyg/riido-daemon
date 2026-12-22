package main

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/teamswyg/riido-contracts/hostintegration"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

type signedOutAdapter struct {
	daemonTestAdapter
	signedIn atomic.Bool
}

func (a *signedOutAdapter) Detect(ctx context.Context, env agentbridge.DetectEnv) (agentbridge.DetectResult, error) {
	res, err := a.daemonTestAdapter.Detect(ctx, env)
	if !a.signedIn.Load() {
		res.Available = false
		res.HealthStatus = hostintegration.ProviderHealthUnavailable
		res.DiagnosticCode = hostintegration.ProviderDiagnosticLoginRequired
	}
	return res, err
}

func TestRefreshLoginTargetsOnlySignedOutClaudeOrCodex(t *testing.T) {
	for _, kind := range []string{"claude", "codex", "cursor"} {
		t.Run(kind, func(t *testing.T) {
			adapter := &signedOutAdapter{daemonTestAdapter: daemonTestAdapter{name: kind}}
			actors, err := newDaemonRuntimeActors(dynamicSaaSRuntimeSettings(), []agentbridge.Adapter{adapter}, nil)
			if err != nil {
				t.Fatal(err)
			}
			rt := actors[0]
			ctx := t.Context()
			if err := rt.Start(ctx); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = rt.Stop(context.Background()) })
			status, err := rt.Status(ctx)
			if err != nil || status.Capabilities[0].Available {
				t.Fatal("expected signed out")
			}
			adapter.signedIn.Store(true)
			if refreshLogin(ctx, "other", actors) {
				t.Fatal("wrong runtime accepted")
			}
			supported := kind != "cursor"
			if refreshLogin(ctx, status.RuntimeID, actors) != supported {
				t.Fatal("refresh not scoped to installed login providers")
			}
			after, err := rt.Status(ctx)
			if err != nil || after.Capabilities[0].Available != supported {
				t.Fatal("unexpected status after login")
			}
		})
	}
}
