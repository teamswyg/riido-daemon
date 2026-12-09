package main

import (
	"context"
	"os"
	"os/exec"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
	"github.com/teamswyg/riido-daemon/internal/process/execwindow"
	"github.com/teamswyg/riido-daemon/internal/provider/acp"
	claudeprovider "github.com/teamswyg/riido-daemon/internal/provider/claude"
)

// The embedded catalog keeps startup responsive. Live discovery replaces it
// from the actor's background probe, preserving the prior catalog on failure.
func refreshDaemonRuntimeModels(ctx context.Context, capability runtimeactor.Capability) []runtimeactor.RuntimeModel {
	var args []string
	switch capability.Provider {
	case "gemini", "copilot", "antigravity":
		models := acp.Models(capability.Executable)
		out := daemonRuntimeModels(capability.Provider)
		for _, model := range models {
			out = append(out, runtimeactor.RuntimeModel{ModelID: model.ID, Label: model.Label})
		}
		return out
	case "cursor":
		args = []string{"models"}
	case "claude":
		models, err := claudeprovider.ModelCatalog(ctx, capability.Executable)
		if err != nil {
			return nil
		}
		out := make([]runtimeactor.RuntimeModel, 0, len(models))
		for _, model := range models {
			out = append(out, runtimeactor.RuntimeModel{ModelID: model.ModelID, Label: model.Label})
		}
		return normalizeRuntimeModels(out, "")
	default:
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, capability.Executable, args...)
	execwindow.Hide(cmd)
	body, err := cmd.CombinedOutput()
	if err != nil {
		return nil
	}
	switch capability.Provider {
	case "cursor":
		return parseCursorRuntimeModelList(body, cursorRuntimeDefaultModel(os.UserHomeDir).ModelID)
	}
	return nil
}
