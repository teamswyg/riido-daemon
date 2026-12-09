package runtimeactor

import (
	providercap "github.com/teamswyg/riido-contracts/provider/capability"
	providercatalog "github.com/teamswyg/riido-contracts/provider/catalog"
)

func profileForProvider(provider string) capabilityProfile {
	providerKind := providercatalog.Normalize(provider)
	switch {
	case providercatalog.IsClaudeFamily(provider):
		return claudeCapabilityProfile()
	case providerKind == providercatalog.KindCodex:
		return codexCapabilityProfile()
	case providerKind == providercatalog.KindOpenClaw:
		return openClawCapabilityProfile()
	case providerKind == providercatalog.KindCursor:
		return cursorCapabilityProfile()
	case providerKind == "gemini" || providerKind == "copilot" || providerKind == "antigravity":
		return capabilityProfile{protocolKind: providercap.ProtocolKind(string(providerKind) + "-acp"), protocolMaturity: providercap.ProtocolMaturityExperimental, eventStreamFormat: providercap.EventStreamFormatJSONRPCNotifications, supportsPermissionControl: true, supportsApprovalProtocol: true, supportsWorktree: true, defaultSandboxMode: "provider-managed", defaultApprovalPolicy: "on-request"}
	default:
		return unknownCapabilityProfile(providerKind)
	}
}

func unknownCapabilityProfile(providerKind providercatalog.Kind) capabilityProfile {
	return capabilityProfile{
		protocolKind:          providercap.ProtocolKind(string(providerKind) + "-unknown"),
		protocolMaturity:      providercap.ProtocolMaturityUnknown,
		eventStreamFormat:     providercap.EventStreamFormatUnknown,
		defaultSandboxMode:    "unknown",
		defaultApprovalPolicy: "unknown",
	}
}
