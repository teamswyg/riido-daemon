package runtimeactor

import (
	"testing"
	"time"

	"github.com/teamswyg/riido-contracts/hostintegration"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func acpUnknownCapability() Capability {
	return Capability{Provider: "gemini", CapabilityFingerprint: "fp", Available: true, HealthStatus: hostintegration.ProviderHealthUnknown, DiagnosticCode: hostintegration.ProviderDiagnosticAuthProbeFailed}
}

func TestSessionAuthFailureMarksACPRuntimeLoginRequired(t *testing.T) {
	now := time.Unix(1000, 0)
	caps := []Capability{acpUnknownCapability()}
	blocks := map[string]sessionAuthBlock{}
	recordSessionAuthResult(blocks, caps, "gemini", "fp", agentbridge.Result{Status: agentbridge.ResultFailed, Error: "gemini provider login is required (ACP authentication required)"}, now)
	if caps[0].Available || caps[0].HealthStatus != hostintegration.ProviderHealthUnavailable || caps[0].DiagnosticCode != hostintegration.ProviderDiagnosticLoginRequired {
		t.Fatalf("capability not marked login-required: %+v", caps[0])
	}

	// A periodic refresh resets ACP to unknown; the overlay must survive it.
	caps[0] = acpUnknownCapability()
	reapplySessionAuthFailures(blocks, caps, now.Add(time.Minute))
	if caps[0].DiagnosticCode != hostintegration.ProviderDiagnosticLoginRequired {
		t.Fatalf("overlay lost after refresh: %+v", caps[0])
	}

	// After the TTL the runtime is admitted again.
	caps[0] = acpUnknownCapability()
	reapplySessionAuthFailures(blocks, caps, now.Add(sessionAuthBlockTTL))
	if !caps[0].Available || len(blocks) != 0 {
		t.Fatalf("overlay not expired: %+v %v", caps[0], blocks)
	}
}

func TestSessionAuthOverlayIgnoresOtherFailuresAndChangedRuntime(t *testing.T) {
	now := time.Unix(1000, 0)
	caps := []Capability{acpUnknownCapability()}
	blocks := map[string]sessionAuthBlock{}
	recordSessionAuthResult(blocks, caps, "gemini", "fp", agentbridge.Result{Status: agentbridge.ResultFailed, Error: "ACP request failed (-32602): invalid params"}, now)
	if !caps[0].Available || len(blocks) != 0 {
		t.Fatalf("non-auth failure changed runtime: %+v", caps[0])
	}
	recordSessionAuthResult(blocks, caps, "gemini", "fp", agentbridge.Result{Status: agentbridge.ResultFailed, Error: "gemini provider login is required (ACP authentication required)"}, now)
	caps[0] = acpUnknownCapability()
	caps[0].CapabilityFingerprint = "fp-upgraded"
	reapplySessionAuthFailures(blocks, caps, now.Add(time.Minute))
	if !caps[0].Available || len(blocks) != 0 {
		t.Fatalf("overlay applied to changed runtime: %+v", caps[0])
	}
}

func TestSessionAuthOverlayClearedBySuccessfulSession(t *testing.T) {
	now := time.Unix(1000, 0)
	caps := []Capability{acpUnknownCapability()}
	blocks := map[string]sessionAuthBlock{"gemini": {fingerprint: "fp", until: now.Add(time.Hour)}}
	recordSessionAuthResult(blocks, caps, "gemini", "fp", agentbridge.Result{Status: agentbridge.ResultCompleted}, now)
	if len(blocks) != 0 {
		t.Fatalf("successful session did not clear overlay: %v", blocks)
	}
}

func TestManagedLoginRequiresNewVerifiedActivation(t *testing.T) {
	now := time.Now()
	caps := []Capability{{Provider: "muse", CapabilityFingerprint: "fp", managedActivation: "first", Available: true}}
	blocks := map[string]sessionAuthBlock{}
	recordSessionAuthResult(blocks, caps, "muse", "fp", agentbridge.Result{Status: agentbridge.ResultFailed, Error: acpSessionAuthMarker}, now)
	caps[0].Available = true
	reapplySessionAuthFailures(blocks, caps, now)
	if caps[0].Available {
		t.Fatal("same installation cleared login failure")
	}
	caps[0].managedActivation = "reconnected"
	caps[0].Available = true
	reapplySessionAuthFailures(blocks, caps, now)
	if !caps[0].Available || len(blocks) != 0 {
		t.Fatal("successful reauthentication still blocked")
	}
}
