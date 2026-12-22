package main

import (
	"os"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
	"github.com/teamswyg/riido-daemon/internal/provider/claude"
	"github.com/teamswyg/riido-daemon/internal/provider/codex"
	"github.com/teamswyg/riido-daemon/internal/provider/cursor"
	"github.com/teamswyg/riido-daemon/internal/provider/openclaw"
)

func daemonRuntimeModels(provider string) []runtimeactor.RuntimeModel {
	switch strings.TrimSpace(provider) {
	case codex.Name:
		return liveCodexRuntimeModels()
	case cursor.Name:
		return cursorRuntimeModels(os.UserHomeDir)
	case openclaw.Name:
		return liveOpenClawRuntimeModels()
	case claude.Name:
		return claudeRuntimeModels()
	case "gemini":
		return []runtimeactor.RuntimeModel{{ModelID: "gemini-default", Label: "Gemini CLI default", IsDefault: true}}
	case "muse":
		return []runtimeactor.RuntimeModel{{ModelID: "runtime-default", Label: "Muse Code", IsDefault: true}}
	case "gemini_google":
		return []runtimeactor.RuntimeModel{{ModelID: "runtime-default", Label: "Gemini", IsDefault: true}}
	case "antigravity":
		return []runtimeactor.RuntimeModel{{ModelID: "runtime-default", Label: "Antigravity default", IsDefault: true}}
	case "copilot":
		return []runtimeactor.RuntimeModel{{ModelID: "runtime-default", Label: "GitHub Copilot default", IsDefault: true}}
	default:
		return nil
	}
}
