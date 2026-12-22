package main

import (
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/provider/acp"
)

// builtinAgentAdapters returns the canonical provider adapter set used by both
// the bridge CLI and the daemon runtime. Order is deterministic.
func builtinAgentAdapters() []agentbridge.Adapter {
	return []agentbridge.Adapter{
		bridgeClaudeAdapter{},
		bridgeCodexAdapter{},
		bridgeOpenClawAdapter{},
		bridgeCursorAdapter{},
		bridgeACPAdapter{acp.Adapter{Provider: "gemini"}},
		bridgeACPAdapter{acp.Adapter{Provider: "copilot"}},
		bridgeACPAdapter{acp.Adapter{Provider: "antigravity"}},
		bridgeACPAdapter{acp.Adapter{Provider: "gemini_google"}},
		bridgeACPAdapter{acp.Adapter{Provider: "muse"}},
	}
}

func builtinDaemonAgentAdapters(socketPath string) []agentbridge.Adapter {
	return []agentbridge.Adapter{
		bridgeClaudeAdapter{approvalSocket: socketPath, betaFullAccess: true},
		bridgeCodexAdapter{},
		bridgeOpenClawAdapter{},
		bridgeCursorAdapter{},
		bridgeACPAdapter{acp.Adapter{Provider: "gemini"}},
		bridgeACPAdapter{acp.Adapter{Provider: "copilot"}},
		bridgeACPAdapter{acp.Adapter{Provider: "antigravity"}},
		bridgeACPAdapter{acp.Adapter{Provider: "gemini_google"}},
		bridgeACPAdapter{acp.Adapter{Provider: "muse"}},
	}
}
