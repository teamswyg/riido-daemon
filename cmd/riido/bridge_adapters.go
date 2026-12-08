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
		acp.Adapter{Provider: "gemini"},
		acp.Adapter{Provider: "copilot"},
		acp.Adapter{Provider: "antigravity"},
	}
}

func builtinDaemonAgentAdapters(socketPath string) []agentbridge.Adapter {
	return []agentbridge.Adapter{
		bridgeClaudeAdapter{approvalSocket: socketPath, betaFullAccess: true},
		bridgeCodexAdapter{},
		bridgeOpenClawAdapter{},
		bridgeCursorAdapter{},
		acp.Adapter{Provider: "gemini"},
		acp.Adapter{Provider: "copilot"},
		acp.Adapter{Provider: "antigravity"},
	}
}
