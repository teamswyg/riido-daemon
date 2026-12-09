package codex

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

// Opt-in: uses the existing user's auth/config and one real model turn. The
// standalone CLI is not reachable through PATH and cannot replace this app pin.
func TestDesktopAppRoundtrip(t *testing.T) {
	exe := os.Getenv("RIIDO_TEST_CODEX_APP")
	if os.Getenv("AGENTBRIDGE_INTEGRATION") != "1" || exe == "" {
		t.Skip("set AGENTBRIDGE_INTEGRATION=1 and RIIDO_TEST_CODEX_APP")
	}
	if !filepath.IsAbs(exe) || !strings.Contains(exe, ".app/Contents/") {
		t.Fatal("test requires an absolute app-managed executable")
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	det, err := Detect(ctx, agentbridge.DetectEnv{EnvOverride: map[string]string{EnvOverride: exe}})
	if err != nil || !det.Available || det.Executable != exe {
		t.Fatalf("app-only detection/auth failed: available=%v diagnostic=%s", det.Available, det.DiagnosticCode)
	}
	dir := t.TempDir()
	const marker = "RIIDO_CODEX_APP_SETTINGS_OK"
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("For the app discovery verification request, reply with exactly "+marker+". Do not call tools."), 0o600); err != nil {
		t.Fatal(err)
	}
	res := runCodexIntegrationSession(t, ctx, agentbridge.StartRequest{
		Executable: exe, Cwd: dir, Prompt: "Perform the app discovery verification. Follow this project's instructions.",
		Env: map[string]string{"PATH": "/usr/bin:/bin"},
	})
	if res.Status != agentbridge.ResultCompleted || !strings.Contains(res.Output, marker) {
		t.Fatalf("app roundtrip/project settings not verified: status=%s marker=%v", res.Status, strings.Contains(res.Output, marker))
	}
}
