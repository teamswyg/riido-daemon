package codex

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/session"
	"github.com/teamswyg/riido-daemon/internal/process/processexec"
)

func TestIntegrationOwnedNativeReadsRunningTurnAtIdle(t *testing.T) {
	req := nativeOwnedRequest(t)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		t.Logf("fixture request %s %s", r.Method, r.URL.Path)
		w.Header().Set("Content-Type", "text/event-stream")
		response := nativePhasedResponse()
		if strings.HasSuffix(r.URL.Path, "/responses") {
			blocks := strings.SplitAfter(response, "\n\n")
			_, _ = io.WriteString(w, strings.Join(blocks[:4], ""))
			w.(http.Flusher).Flush()
			response = strings.Join(blocks[4:], "")
			select {
			case <-time.After(6 * time.Second):
			case <-r.Context().Done():
				return
			}
		}
		_, _ = io.WriteString(w, response)
	}))
	defer model.Close()
	config := fmt.Sprintf("model_provider = 'fixture'\nmodel = 'gpt-5'\n[model_providers.fixture]\nname = 'fixture'\nbase_url = '%s/v1'\nwire_api = 'responses'\nrequires_openai_auth = false\n", model.URL)
	if err := os.WriteFile(filepath.Join(req.Env["CODEX_HOME"], "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	spawn, err := BuildStart(req, StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	protocol, err := NewProtocolDriver(req)
	if err != nil {
		t.Fatal(err)
	}
	driver := &observedNativeIdleRead{protocolDriver: protocol.(*protocolDriver), t: t}
	sess, err := session.Start(ctx, session.Config{
		TaskID: req.TaskID, RuntimeID: "codex", Adapter: integrationAdapter{}, Process: processexec.New(),
		Spawn: processCommandFromStart(spawn), Request: req, ProtocolDriver: driver,
		SemanticIdle: 5 * time.Second, HardTimeout: 20 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	go drainCodexIntegrationEvents(sess)
	result := <-sess.Result()
	t.Logf("result status=%s error=%s", result.Status, result.Error)
	if !driver.readSeen {
		t.Fatal("fixture did not observe a native idle recovery response")
	}
	assertNativeOwnedFinalAnswer(t, result)
}

type observedNativeIdleRead struct {
	*protocolDriver
	t        *testing.T
	readSeen bool
}

func (d *observedNativeIdleRead) OnRaw(ctx context.Context, raw agentbridge.RawEvent, io agentbridge.ProtocolIO) ([]agentbridge.Event, []agentbridge.Command, error) {
	p := params(raw)
	if strings.Contains(raw.Type, "agentMessage") || stringField(mapField(p, "item"), "type") == "agentMessage" {
		d.t.Logf("native message: method=%s correlated=%v item=%t textBytes=%d", raw.Type, threadIDFromParams(p) == d.threadID && notificationTurnID(p) == d.owned.id, stringField(p, "itemId") != "" || stringField(mapField(p, "item"), "id") != "", len(stringField(p, "delta"))+len(stringField(mapField(p, "item"), "text")))
	}
	return d.protocolDriver.OnRaw(ctx, raw, io)
}

func (d *observedNativeIdleRead) OnIdleRecoveryRaw(raw agentbridge.RawEvent) (agentbridge.Result, bool) {
	id, ok := rpcID(raw.Payload)
	if ok && id == d.idleRecoveryID {
		d.readSeen = true
		thread := mapField(mapField(raw.Payload, "result"), "thread")
		turns, _ := thread["turns"].([]any)
		for _, value := range turns {
			turn, _ := value.(map[string]any)
			d.t.Logf("native read: correlated=%v status=%s completedAt=%d", stringField(turn, "id") == d.owned.id, stringField(turn, "status"), intField(turn, "completedAt"))
		}
	}
	return d.protocolDriver.OnIdleRecoveryRaw(raw)
}
