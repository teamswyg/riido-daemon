package supervisor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/bridge"
	"github.com/teamswyg/riido-daemon/internal/workdir"
)

func TestWorkspaceRuntimeInstructionsPreserveRepositoryAndReachProvider(t *testing.T) {
	for _, provider := range []string{"codex", "claude", "openclaw", "cursor", "gemini"} {
		t.Run(provider, func(t *testing.T) {
			adapter := workdir.NewFSAdapter(t.TempDir())
			ws, err := adapter.Prepare(workdir.TaskID{Workspace: "workspace", Task: "task"})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(ws.Workdir, workdir.ProviderConfigFilename(provider))
			if err := os.WriteFile(path, []byte("repository instructions\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			actor := &Actor{cfg: Config{Workdir: adapter}}
			req := &bridge.TaskRequest{Provider: bridge.Provider(provider), Prompt: "user task", SystemPrompt: "existing system", Metadata: map[string]string{
				MetadataAgentIdentity: "Agent identity", MetadataWorkflow: "quick-create", agentbridge.MetadataTelemetryContract: "system-prompt",
			}}
			native, err := actor.resolveNativeWorkspaceConfig(req)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := actor.injectWorkspaceRuntimeConfig(ws, req, "protocol", native); err != nil {
					t.Fatal(err)
				}
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "repository instructions\n" {
				t.Fatal("repository instruction changed")
			}
			target := req.Prompt
			if req.SystemPrompt != "existing system" || !strings.HasPrefix(target, "user task") {
				t.Fatal("existing task or system instructions changed")
			}
			for _, want := range []string{"Agent identity", "workflow: quick-create", "## Hard rules"} {
				if !strings.Contains(target, want) {
					t.Fatalf("runtime section missing %q", want)
				}
			}
			if strings.Count(target, "# Runtime configuration") != 1 {
				t.Fatal("runtime section duplicated")
			}
		})
	}
}
