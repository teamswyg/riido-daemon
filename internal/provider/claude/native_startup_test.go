package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/session"
	"github.com/teamswyg/riido-daemon/internal/process/processexec"
	"github.com/teamswyg/riido-daemon/internal/workdir"
)

// Opt-in native CLI transport test. No user configuration or paid API is used.
// On Windows processexec applies the same CREATE_NO_WINDOW flags as the daemon.
func TestClaudeStartupNativeCLI(t *testing.T) {
	executable := os.Getenv("RIIDO_TEST_CLAUDE_EXECUTABLE")
	if executable == "" {
		t.Skip("set RIIDO_TEST_CLAUDE_EXECUTABLE to a native Claude binary")
	}
	for _, mode := range []PermissionMode{PermissionModeApproval, PermissionModeBypassDangerous} {
		t.Run(string(mode), func(t *testing.T) {
			testClaudeNativeStartup(t, executable, mode, "Reply with OK only.", nativeStartupOptions{})
		})
	}
	t.Run("large-input", func(t *testing.T) {
		testClaudeNativeStartup(t, executable, PermissionModeBypassDangerous, "Reply with OK only.\n"+strings.Repeat("x", 2*1024*1024), nativeStartupOptions{})
	})
	t.Run("rejected-launch", func(t *testing.T) {
		testClaudeNativeStartup(t, executable, PermissionModeBypassDangerous, strings.Repeat("x", 2*1024*1024), nativeStartupOptions{invalid: true})
	})
}

type nativeStartupOptions struct{ invalid, resumeBackground, silentWait, disableGrace bool }

func testClaudeNativeStartup(t *testing.T, executable string, mode PermissionMode, prompt string, opts nativeStartupOptions) {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		var request struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fixture := "testdata/native-startup.sse"
		if opts.silentWait && calls.Load() == 1 {
			fixture = "testdata/native-silent-tool.sse"
		}
		body, err := os.ReadFile(fixture)
		if err != nil {
			t.Error(err)
			return
		}
		fmt.Fprint(w, strings.ReplaceAll(string(body), "MODEL", request.Model))
	}))
	defer server.Close()
	dir := t.TempDir()
	workspaceAdapter := workdir.NewFSAdapter(filepath.Join(dir, "runs"))
	workspace, err := workspaceAdapter.Prepare(workdir.TaskID{Workspace: "test", Task: "startup", Run: "native"})
	if err != nil {
		t.Fatal(err)
	}
	if err := workspaceAdapter.InjectRuntimeConfig(workspace, workdir.RuntimeConfig{Provider: "claude", ProtocolKind: "claude-stream-json"}); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config")
	if err := os.Mkdir(config, 0o700); err != nil {
		t.Fatal(err)
	}
	mcp := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(mcp, []byte(`{"mcpServers":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	req := agentbridge.StartRequest{
		Executable: executable, Cwd: workspace.Workdir, Prompt: prompt,
		Env: map[string]string{
			"CLAUDE_CONFIG_DIR":                        config,
			"ANTHROPIC_API_KEY":                        "riido-local-test-only",
			"ANTHROPIC_BASE_URL":                       server.URL,
			"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
			"DISABLE_AUTOUPDATER":                      "1",
			"CLAUDECODE":                               "", "CLAUDE_CODE_OAUTH_TOKEN": "",
		},
	}
	if opts.resumeBackground {
		req.ResumeSessionID = writeNativeBackgroundFixture(t, config, workspace.Workdir)
	}
	if opts.invalid {
		req.CustomArgs = []string{"--riido-invalid-startup-fixture"}
	}
	spawn, err := BuildStart(req, StartOptions{PermissionMode: mode, BetaFullAccessAllowed: true, MCPConfigPath: mcp})
	if err != nil {
		t.Fatal(err)
	}
	driver, err := NewProtocolDriver(req)
	if err != nil {
		t.Fatal(err)
	}
	var idle time.Duration
	if opts.silentWait {
		idle = 2 * time.Second
	}
	if opts.disableGrace {
		driver = struct{ agentbridge.ProtocolDriver }{driver}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	sess, err := session.Start(ctx, session.Config{
		Adapter: integrationAdapter{}, Process: processexec.New(),
		Spawn: claudeIntegrationSpawn(spawn), ProtocolDriver: driver, SemanticIdle: idle,
	})
	if err != nil {
		t.Fatal(err)
	}
	var logs []string
	for event := range sess.Events() {
		if event.Kind == agentbridge.EventLog || event.Kind == agentbridge.EventError {
			logs = append(logs, event.Text+event.Err)
		}
	}
	result := <-sess.Result()
	if opts.disableGrace {
		if result.Status != agentbridge.ResultTimeout || result.Error != "semantic idle timeout" || calls.Load() != 1 {
			t.Fatalf("silent-tool regression not reproduced: result=%+v calls=%d", result, calls.Load())
		}
		return
	}
	if opts.silentWait && calls.Load() != 2 {
		t.Fatalf("expected one tool and one answer request, got %d", calls.Load())
	}
	if opts.invalid {
		if result.Status != agentbridge.ResultFailed || !strings.Contains(result.Error, "unknown option") || calls.Load() != 0 {
			t.Fatalf("native startup error was lost: status=%s error=%q calls=%d logs=%v", result.Status, result.Error, calls.Load(), logs)
		}
		return
	}
	if opts.resumeBackground && (result.SessionID != req.ResumeSessionID || calls.Load() != 1) {
		t.Fatalf("resume must answer once in the same session: session=%q calls=%d", result.SessionID, calls.Load())
	}
	if result.Status != agentbridge.ResultCompleted || strings.TrimSpace(result.Output) != "OK" || calls.Load() == 0 {
		t.Fatalf("native CLI status=%s output=%q error=%q calls=%d logs=%v", result.Status, result.Output, result.Error, calls.Load(), logs)
	}
}
