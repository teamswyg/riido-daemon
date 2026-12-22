package runtimeactor

import (
	"context"
	"strings"
	"time"

	"github.com/teamswyg/riido-contracts/hostintegration"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

// acpSessionAuthMarker matches provider/acp.ACPAuthRequiredMessage.
const acpSessionAuthMarker = "ACP authentication required"

// sessionAuthBlockTTL keeps a session-observed login failure visible to the UI.
// ACP detection cannot check login, so every refresh would otherwise reset the
// runtime to "unknown" and hide the reconnect action. After the TTL the runtime
// is admitted again; a still-missing login is re-observed on the next session.
const sessionAuthBlockTTL = 10 * time.Minute

type sessionAuthBlock struct {
	activation  string
	fingerprint string
	reason      string
	until       time.Time
}

func isACPProvider(provider string) bool {
	return provider == "gemini" || provider == "copilot" || provider == "antigravity" || provider == "muse" || provider == "gemini_google"
}

// recordSessionAuthFailure runs in the actor loop when a task's session is done.
func recordSessionAuthFailure(blocks map[string]sessionAuthBlock, caps []Capability, task *runningTask, now time.Time) {
	if task == nil || task.handle == nil || task.handle.session == nil || !isACPProvider(task.provider) {
		return
	}
	recordSessionAuthResult(blocks, caps, task.provider, task.capabilityFingerprint, task.handle.session.TerminalResult(), now)
}

func recordSessionAuthResult(blocks map[string]sessionAuthBlock, caps []Capability, provider, fingerprint string, result agentbridge.Result, now time.Time) {
	if result.Status != agentbridge.ResultFailed || !strings.Contains(result.Error, acpSessionAuthMarker) {
		if result.Status == agentbridge.ResultCompleted {
			delete(blocks, provider)
		}
		return
	}
	activation := ""
	if idx := capabilityIndexForProvider(caps, provider); idx >= 0 {
		activation = caps[idx].managedActivation
	}
	blocks[provider] = sessionAuthBlock{activation: activation, fingerprint: fingerprint, reason: result.Error, until: now.Add(sessionAuthBlockTTL)}
	reapplySessionAuthFailures(blocks, caps, now)
}

// reapplySessionAuthFailures overlays login-required on unchanged ACP runtimes.
func reapplySessionAuthFailures(blocks map[string]sessionAuthBlock, caps []Capability, now time.Time) {
	for provider, block := range blocks {
		idx := capabilityIndexForProvider(caps, provider)
		if idx < 0 || !now.Before(block.until) || caps[idx].CapabilityFingerprint != block.fingerprint || (caps[idx].Available && caps[idx].managedActivation != "" && caps[idx].managedActivation != block.activation) {
			delete(blocks, provider)
			continue
		}
		caps[idx].Available = false
		caps[idx].HealthStatus = hostintegration.ProviderHealthUnavailable
		caps[idx].DiagnosticCode = hostintegration.ProviderDiagnosticLoginRequired
		caps[idx].Reason = block.reason
	}
}

// applySessionAuthFailures fences sessions using the overlaid observation, so
// an inconclusive Detect cannot hide a session-confirmed authentication failure.
func applySessionAuthFailures(blocks map[string]sessionAuthBlock, caps []Capability, inFlight map[string]*runningTask, now time.Time) {
	reapplySessionAuthFailures(blocks, caps, now)
	for _, capability := range caps {
		blockUnauthenticatedTasks(context.Background(), inFlight, capability)
	}
}
