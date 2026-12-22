package saasplane

import (
	"sort"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
	"github.com/teamswyg/riido-daemon/pkg/util/textutil"
)

func sortedRuntimeSnapshots(in map[string]RuntimeSnapshotRecord) []RuntimeSnapshotRecord {
	out := make([]RuntimeSnapshotRecord, 0, len(in))
	for _, runtime := range in {
		out = append(out, runtime)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].RuntimeID < out[j].RuntimeID
	})
	return out
}

func runtimeSnapshotFromRegistration(rt controlplane.RuntimeRegistration) (RuntimeSnapshotRecord, string, bool) {
	runtimeID := strings.TrimSpace(rt.RuntimeID)
	provider := providerFromRuntimeID(textutil.FirstNonEmptyTrimmed(rt.Provider, runtimeID))
	if runtimeID == "" || provider == "" {
		return RuntimeSnapshotRecord{}, "", false
	}
	availability, detectionState := runtimeAvailability(rt, provider)
	return RuntimeSnapshotRecord{
		RuntimeID:                 runtimeID,
		Kind:                      runtimeKindForProvider(provider),
		Availability:              availability,
		DetectionState:            detectionState,
		ProviderVersion:           runtimeProviderVersion(rt, provider),
		ProviderVersionObservedAt: rt.CapabilityAttributes["provider."+provider+".provider_version_observed_at"],
		HealthStatus:              runtimeProviderHealthStatus(rt, provider),
		DiagnosticCode:            runtimeProviderDiagnosticCode(rt, provider),
		DiagnosticSummary:         runtimeProviderDiagnosticSummary(rt, provider),
		RequiresExperimentalOptIn: runtimeRequiresExperimentalOptIn(rt, provider),
		LoginMethod:               runtimeLoginMethod(rt, provider),
		Models:                    runtimeModels(rt.Models),
	}, strings.TrimSpace(rt.DeviceName), true
}

func runtimeAvailability(rt controlplane.RuntimeRegistration, provider string) (string, string) {
	health := runtimeProviderHealthStatus(rt, provider)
	code := runtimeProviderDiagnosticCode(rt, provider)
	// A verified ACP executable is eligible for its first authenticated session.
	// Keep health/diagnostics unknown in the projection; never claim login success.
	acp := provider == "gemini" || provider == "copilot" || provider == "antigravity" || provider == "muse" || provider == "gemini_google"
	prefix := "provider." + provider + "."
	if health == "unknown" && code == "auth-probe-failed" && acp && rt.Capabilities[prefix+"available"] && rt.CapabilityAttributes[prefix+"protocol_kind"] == provider+"-acp" {
		return "online", "detected"
	}
	if health == "unknown" {
		return "offline", "error"
	}
	if health == "unavailable" {
		if code == "executable-missing" || code == "none" {
			return "offline", "missing"
		}
		return "offline", "detected"
	}
	if available, ok := rt.Capabilities["provider."+provider+".available"]; ok && !available {
		return "offline", "missing"
	}
	return "online", "detected"
}
