package supervisor

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/provider/codex"
)

// Uses real CLI protocol/processes with an isolated home and local model stub.
// Detection substitutes only fixture authentication: no user credentials or chats.
type nativeUpgradeAdapter struct{ executable, home string }

func (a *nativeUpgradeAdapter) Name() string { return "codex" }
func (a *nativeUpgradeAdapter) Detect(ctx context.Context, _ agentbridge.DetectEnv) (agentbridge.DetectResult, error) {
	out, err := exec.CommandContext(ctx, a.executable, "--version").Output()
	r := codex.ExecutableCapability(a.executable)
	r.Version = strings.TrimSpace(string(out))
	return r, err
}

func (a *nativeUpgradeAdapter) BuildStart(r agentbridge.StartRequest) (agentbridge.StartCommand, error) {
	r.Env["CODEX_HOME"] = a.home
	return codex.BuildStart(r, codex.StartOptions{})
}
func (*nativeUpgradeAdapter) NewParser() agentbridge.Parser { return codex.NewParser() }
func (*nativeUpgradeAdapter) Translate(r agentbridge.RawEvent) ([]agentbridge.Event, []agentbridge.Command, error) {
	return codex.Translate(r)
}
func (*nativeUpgradeAdapter) BlockedArgs() []string { return codex.BlockedArgs() }
func (*nativeUpgradeAdapter) NewProtocolDriver(r agentbridge.StartRequest) (agentbridge.ProtocolDriver, error) {
	return codex.NewProtocolDriver(r)
}

func nativeUpgradeHome(t *testing.T) string {
	t.Helper()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		emit := func(kind string, d map[string]any) {
			d["type"] = kind
			b, _ := json.Marshal(d)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, b)
		}
		emit("response.created", map[string]any{"response": map[string]any{"id": "fixture", "object": "response", "status": "in_progress", "output": []any{}}})
		item := map[string]any{"id": "message", "type": "message", "role": "assistant", "phase": "final_answer", "status": "in_progress", "content": []any{}}
		emit("response.output_item.added", map[string]any{"output_index": 0, "item": item})
		emit("response.output_text.delta", map[string]any{"item_id": "message", "output_index": 0, "content_index": 0, "delta": "native upgrade fixture"})
		item["status"] = "completed"
		item["content"] = []any{map[string]any{"type": "output_text", "text": "native upgrade fixture", "annotations": []any{}}}
		emit("response.output_item.done", map[string]any{"output_index": 0, "item": item})
		emit("response.completed", map[string]any{"response": map[string]any{"id": "fixture", "object": "response", "status": "completed", "output": []any{item}, "usage": map[string]any{"input_tokens": 1, "output_tokens": 1, "total_tokens": 2}}})
	}))
	t.Cleanup(model.Close)
	home := t.TempDir()
	config := fmt.Sprintf("model_provider = 'fixture'\nmodel = 'gpt-5'\n[model_providers.fixture]\nname = 'fixture'\nbase_url = '%s/v1'\nwire_api = 'responses'\nrequires_openai_auth = false\n", model.URL)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}
