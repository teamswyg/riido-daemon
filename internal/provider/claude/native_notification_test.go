package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Reproduced with Claude 2.1.345. The prior background task is a synthetic
// transcript, not a real shell command. Only the local fixture API is called.
func TestClaudeResumeBackgroundNotificationNativeCLI(t *testing.T) {
	executable := os.Getenv("RIIDO_TEST_CLAUDE_EXECUTABLE")
	if executable == "" {
		t.Skip("set RIIDO_TEST_CLAUDE_EXECUTABLE to a native Claude binary")
	}
	testClaudeNativeStartup(t, executable, PermissionModeApproval, "Reply with OK only. Do not run tools.", nativeStartupOptions{resumeBackground: true})
}

func writeNativeBackgroundFixture(t *testing.T, config, cwd string) string {
	t.Helper()
	const sid = "65bdd0bc-7a6a-4000-8000-000000000001"
	output := filepath.Join(config, "bfixture.output")
	rows := []map[string]any{
		{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "Run a harmless background wait."}}}},
		{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "toolu_background", "name": "Bash", "input": map[string]any{"command": "sleep 60", "run_in_background": true}}}}},
		{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_background", "content": "Command running in background with ID: bfixture. Output is being written to: " + output, "is_error": false}}}, "toolUseResult": map[string]any{"stdout": "", "stderr": "", "interrupted": false, "isImage": false, "noOutputExpected": false, "backgroundTaskId": "bfixture", "backgroundOutputPath": output}},
		{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "toolu_wait", "name": "Bash", "input": map[string]any{"command": "sleep 1"}}}}},
		{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_wait", "content": "Exit code 137", "is_error": true}}}},
	}
	var parent any
	var body []byte
	for i, row := range rows {
		uid := fmt.Sprintf("65bdd0bc-7a6a-4000-8000-%012d", i+2)
		row["parentUuid"], row["uuid"], row["isSidechain"] = parent, uid, false
		row["userType"], row["entrypoint"], row["cwd"] = "external", "sdk-cli", cwd
		row["sessionId"], row["version"], row["timestamp"] = sid, "2.1.345", "2026-12-11T08:00:00.000Z"
		if row["type"] == "assistant" {
			msg := row["message"].(map[string]any)
			msg["id"], msg["type"], msg["model"] = "msg_"+uid, "message", "claude-opus-4-6"
			msg["stop_reason"], msg["usage"] = "tool_use", map[string]any{"input_tokens": 1, "output_tokens": 1}
		}
		line, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		body = append(body, append(line, '\n')...)
		parent = uid
	}
	project := filepath.Join(config, "projects", regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(cwd, "-"))
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, sid+".jsonl"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	return sid
}
