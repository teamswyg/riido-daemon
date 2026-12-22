package runtimeactor

import (
	"context"
	"time"

	"github.com/teamswyg/riido-contracts/hostintegration"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

const capabilityProbeFailedReason = "provider probe failed"

func (a *Actor) capabilityRefreshDue(capView Capability, detectedAt time.Time) bool {
	ttl := a.cfg.CapabilityRefreshEvery
	if ttl < 0 {
		return false
	}
	// Desktop activates a managed runtime after browser sign-in. Let the next
	// status read find it without waiting for the regular refresh interval.
	managed := capView.Provider == "muse" || capView.Provider == "gemini_google"
	waitingForActivation := capView.Executable == "" || capView.DiagnosticCode == hostintegration.ProviderDiagnosticLoginRequired
	if managed && !capView.Available && waitingForActivation && a.cfg.Now().Sub(detectedAt) >= time.Second {
		return true
	}
	if !capView.Available && detectedAt.IsZero() {
		return true
	}
	return !detectedAt.IsZero() && a.cfg.Now().Sub(detectedAt) >= ttl
}

func (a *Actor) detectCapabilityAt(ctx context.Context, adapter agentbridge.Adapter, now time.Time) (Capability, error) {
	res, err := adapter.Detect(ctx, a.cfg.DetectEnv)
	if err != nil {
		return Capability{}, err
	}
	return buildRuntimeCapability(a.cfg.RuntimeID, adapter.Name(), res, a.cfg.PolicyBundleVersion, now)
}

func capabilityWithProbeFailure(capability Capability) Capability {
	capability.Available = false
	capability.Reason = capabilityProbeFailedReason
	capability.HealthStatus = hostintegration.ProviderHealthUnknown
	capability.DiagnosticCode = hostintegration.ProviderDiagnosticProbeFailed
	return capability
}
