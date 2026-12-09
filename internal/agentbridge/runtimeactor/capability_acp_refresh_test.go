package runtimeactor

import (
	"context"
	"testing"
	"time"

	"github.com/teamswyg/riido-contracts/hostintegration"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/bridge"
)

func TestACPRefreshPreservesSessionTimeAuthenticationAdmission(t *testing.T) {
	for _, provider := range []string{"gemini", "copilot", "antigravity"} {
		t.Run(provider, func(t *testing.T) {
			detected := availableDetectResult("1.0.0")
			detected.HealthStatus = hostintegration.ProviderHealthUnknown
			detected.DiagnosticCode = hostintegration.ProviderDiagnosticAuthProbeFailed
			adapter := &stubAdapter{name: provider, detected: detected}
			actor, proc := startActor(t, Config{Adapters: []agentbridge.Adapter{adapter}, CapabilityRefreshEvery: -1})
			original := actorStatusCapabilities(t, actor)[0]
			for i := 0; i < 2; i++ {
				if err := actor.RefreshCapability(context.Background(), provider); err != nil {
					t.Fatal(err)
				}
				observed := actorStatusCapabilities(t, actor)[0]
				if !observed.Available || observed.HealthStatus != hostintegration.ProviderHealthUnknown || observed.CapabilityFingerprint != original.CapabilityFingerprint {
					t.Fatalf("ACP refresh lost admission, claimed authentication, or changed identity: %+v", observed)
				}
			}
			if _, err := actor.Submit(context.Background(), bridge.TaskRequest{ID: "first-authenticated-session", Provider: bridge.Provider(provider)}); err != nil {
				t.Fatal(err)
			}
			waitForRunning(t, proc, 0, time.Second)
		})
	}
}

func TestACPRefreshDoesNotAdmitUnavailableOrFailedProbes(t *testing.T) {
	original := Capability{Provider: "antigravity", Executable: "/agy", Version: "1", ProtocolKind: "antigravity-acp", CapabilityFingerprint: "same"}
	for _, tc := range []struct {
		name       string
		available  bool
		health     hostintegration.ProviderHealthStatus
		diagnostic hostintegration.ProviderDiagnosticCode
	}{
		{"explicit-unavailability", false, hostintegration.ProviderHealthUnknown, hostintegration.ProviderDiagnosticAuthProbeFailed},
		{"confirmed-logout", true, hostintegration.ProviderHealthUnavailable, hostintegration.ProviderDiagnosticLoginRequired},
		{"version-probe-failure", true, hostintegration.ProviderHealthUnknown, hostintegration.ProviderDiagnosticVersionProbeFailed},
		{"generic-probe-failure", true, hostintegration.ProviderHealthUnknown, hostintegration.ProviderDiagnosticProbeFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observed := original
			observed.Available, observed.HealthStatus, observed.DiagnosticCode = tc.available, tc.health, tc.diagnostic
			if retained := retainCapabilityProbeIdentity(original, observed); retained.Available {
				t.Fatalf("failed observation admitted work: %+v", retained)
			}
		})
	}
}
