package main

import (
	"context"

	"github.com/teamswyg/riido-contracts/hostintegration"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
)

// Refresh only a signed-out local runtime. The request never carries credentials
// or an executable. The actor's own authentication probe decides availability.
func refreshLogin(ctx context.Context, runtimeID string, runtimes []*runtimeactor.Actor) bool {
	if runtimeID == "" {
		return false
	}
	for _, rt := range runtimes {
		status, err := rt.Status(ctx)
		if err != nil || status.RuntimeID != runtimeID {
			continue
		}
		for _, capability := range status.Capabilities {
			if capability.Provider != "claude" && capability.Provider != "codex" {
				continue
			}
			if capability.Available {
				return true
			}
			if capability.DiagnosticCode != hostintegration.ProviderDiagnosticLoginRequired {
				return false
			}
			return rt.RefreshCapability(ctx, capability.Provider) == nil
		}
	}
	return false
}
