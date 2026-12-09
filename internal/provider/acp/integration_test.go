package acp

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/bridge"
	"github.com/teamswyg/riido-daemon/internal/process/processexec"
)

func TestIntegrationNativeACP(t *testing.T) {
	provider := os.Getenv("RIIDO_ACP_INTEGRATION_PROVIDER")
	if provider == "" {
		t.Skip("opt-in real CLI test")
	}
	if provider != "copilot" && provider != "gemini" {
		t.Fatal("unsupported integration provider")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	client, err := bridge.New(bridge.Config{Adapters: []agentbridge.Adapter{Adapter{Provider: provider}}, Process: processexec.New(), DefaultTimeout: 90 * time.Second, AutoApprove: func(agentbridge.ToolRef) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	run := func(prompt, id string) agentbridge.Result {
		s, err := client.Run(ctx, bridge.TaskRequest{ID: "acp-integration", Provider: bridge.Provider(provider), Prompt: prompt, Cwd: cwd, ResumeSessionID: id, AllowExperimentalRuntime: true})
		if err != nil {
			t.Fatal(err)
		}
		events := make(chan struct{})
		go func() {
			defer close(events)
			for range s.Events() {
			}
		}()
		result := <-s.Result()
		<-events
		return result
	}
	first := run("Remember the exact marker RIIDO_ACP_9095. Reply only with RIIDO_ACP_9095.", "")
	if first.Status != agentbridge.ResultCompleted || first.SessionID == "" || !strings.Contains(first.Output, "RIIDO_ACP_9095") {
		t.Fatalf("initial run: %+v", first)
	}
	second := run("What exact marker did I ask you to remember? Reply only with that marker.", first.SessionID)
	if second.Status != agentbridge.ResultCompleted || second.SessionID != first.SessionID || !strings.Contains(second.Output, "RIIDO_ACP_9095") {
		t.Fatalf("resume: %+v", second)
	}
	third := run("Create proof.txt containing exactly RIIDO_ACP_9095 in the current directory using a file tool. Then reply DONE.", first.SessionID)
	if third.Status != agentbridge.ResultCompleted {
		t.Fatalf("tool run: %+v", third)
	}
	b, err := os.ReadFile(cwd + "/proof.txt")
	if err != nil || strings.TrimSpace(string(b)) != "RIIDO_ACP_9095" {
		t.Fatalf("tool artifact missing or wrong: %v", err)
	}
	t.Logf("%s prompt, exact-session resume and file tool completed", provider)
}
