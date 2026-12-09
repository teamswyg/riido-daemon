package claude

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

// Opt-in: existing auth/config are inherited; no app cookies or tokens are read
// by the test. The only executable pin is the helper managed by Claude Desktop.
func TestDesktopAppRoundtrip(t *testing.T) {
	exe := os.Getenv("RIIDO_TEST_CLAUDE_APP")
	if os.Getenv("AGENTBRIDGE_INTEGRATION") != "1" || exe == "" {
		t.Skip("set AGENTBRIDGE_INTEGRATION=1 and RIIDO_TEST_CLAUDE_APP")
	}
	if !filepath.IsAbs(exe) || !strings.Contains(exe, "/Claude/claude-code/") {
		t.Fatal("test requires an absolute Desktop-managed native helper")
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	det, err := Detect(ctx, agentbridge.DetectEnv{EnvOverride: map[string]string{EnvOverride: exe}})
	if err != nil || !det.Available || det.Executable != exe {
		t.Fatalf("app-only detection/auth failed: available=%v diagnostic=%s", det.Available, det.DiagnosticCode)
	}
	dir := t.TempDir()
	const marker = "RIIDO_CLAUDE_APP_SETTINGS_OK"
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("For the app discovery verification request, reply with exactly "+marker+". Do not call tools."), 0o600); err != nil {
		t.Fatal(err)
	}
	sess := startClaudeIntegrationSession(t, ctx, agentbridge.StartRequest{
		Executable: exe, Cwd: dir, Prompt: "Perform the app discovery verification. Follow this project's instructions.",
		Env: map[string]string{"PATH": "/usr/bin:/bin"},
	})
	drainClaudeIntegrationEvents(sess)
	res := <-sess.Result()
	if res.Status != agentbridge.ResultCompleted || !strings.Contains(res.Output, marker) {
		t.Fatalf("app roundtrip/project settings not verified: status=%s marker=%v", res.Status, strings.Contains(res.Output, marker))
	}
}
