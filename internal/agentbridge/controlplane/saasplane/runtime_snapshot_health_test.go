package saasplane

import (
	"testing"

	"github.com/teamswyg/riido-contracts/hostintegration"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
)

func TestRuntimeSnapshotProjectsBoundedProviderHealth(t *testing.T) {
	prefix := "provider.codex."
	got, _, ok := runtimeSnapshotFromRegistration(controlplane.RuntimeRegistration{
		RuntimeID:    "daemon:codex",
		Provider:     "codex",
		Capabilities: map[string]bool{prefix + "available": false},
		CapabilityAttributes: map[string]string{
			prefix + "health_status":      "unknown",
			prefix + "diagnostic_code":    "probe-failed",
			prefix + "diagnostic_summary": "provider probe did not complete",
		},
	})
	if !ok || got.HealthStatus != hostintegration.ProviderHealthUnknown || got.DiagnosticCode != hostintegration.ProviderDiagnosticProbeFailed {
		t.Fatalf("runtime snapshot = %+v", got)
	}
	if got.Availability != "offline" || got.DetectionState != "error" {
		t.Fatalf("runtime availability = %+v", got)
	}
}

func TestVerifiedACPExecutableRemainsEligibleForFirstAuthenticatedSession(t *testing.T) {
	for _, provider := range []string{"gemini", "copilot", "antigravity", "codex"} {
		t.Run(provider, func(t *testing.T) {
			prefix := "provider." + provider + "."
			rt := controlplane.RuntimeRegistration{
				RuntimeID: "daemon:" + provider, Provider: provider,
				Capabilities:         map[string]bool{prefix + "available": true},
				CapabilityAttributes: map[string]string{prefix + "health_status": "unknown", prefix + "diagnostic_code": "auth-probe-failed", prefix + "protocol_kind": provider + "-acp"},
			}
			got, _, _ := runtimeSnapshotFromRegistration(rt)
			want := "online"
			if provider == "codex" {
				want = "offline"
			}
			if got.Availability != want || got.HealthStatus != hostintegration.ProviderHealthUnknown || got.DiagnosticCode != "auth-probe-failed" {
				t.Fatalf("snapshot = %+v", got)
			}
			rt.Capabilities[prefix+"available"] = false
			got, _, _ = runtimeSnapshotFromRegistration(rt)
			if got.Availability != "offline" {
				t.Fatalf("unavailable executable became online: %+v", got)
			}
		})
	}
}
