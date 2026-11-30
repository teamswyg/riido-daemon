package codex

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/session"
	"github.com/teamswyg/riido-daemon/internal/process/childenv"
	"github.com/teamswyg/riido-daemon/internal/process/processexec"
)

// Uses a real Codex binary, an isolated home, and a localhost fake model. No
// credentials, user's desktop threads, provider billing or external tools.
func TestIntegrationSharedOwnerStartsQueuedFollowup(t *testing.T) {
	for _, loseAcknowledgement := range []bool{false, true} {
		t.Run(map[bool]string{false: "acknowledged", true: "lost_start_acknowledgement"}[loseAcknowledgement], func(t *testing.T) {
			testNativeSharedOwnerFollowup(t, loseAcknowledgement, false, 0)
		})
	}
}

func TestIntegrationSharedOwnerExitDuringFollowupReconnectsSameThread(t *testing.T) {
	testNativeSharedOwnerFollowup(t, false, true, 0)
}

func TestIntegrationSharedOwnerRecoversWithoutExiting(t *testing.T) {
	testNativeSharedOwnerFollowup(t, false, false, 2)
}

func testNativeSharedOwnerFollowup(t *testing.T, loseAcknowledgement, ownerExits bool, connectionFailures int) {
	t.Helper()
	exe := os.Getenv("RIIDO_CODEX_NATIVE_TEST_EXECUTABLE")
	if exe == "" {
		t.Skip("set RIIDO_CODEX_NATIVE_TEST_EXECUTABLE to a Codex binary")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	companion := newNativeSharedCompanion()
	var modelCalls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		modelCalls.Add(1)
		companion.respond(w, r)
	}))
	defer model.Close()
	defer companion.unblock()
	home := t.TempDir()
	config := fmt.Sprintf("model_provider = 'fixture'\nmodel = 'gpt-5'\n[model_providers.fixture]\nname = 'fixture'\nbase_url = '%s/v1'\nwire_api = 'responses'\nrequires_openai_auth = false\n", model.URL)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	req := agentbridge.StartRequest{Executable: exe, TaskID: "native-followup", Cwd: home, Prompt: "Reply OK only.", Env: map[string]string{"CODEX_HOME": home}}
	owner := exec.CommandContext(ctx, exe, "app-server", "--listen", "unix://")
	owner.Env = append(childenv.Environ(), "CODEX_HOME="+home)
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	var stopOnce sync.Once
	stopOwner := func() { stopOnce.Do(func() { _ = owner.Process.Kill(); _ = owner.Wait() }) }
	defer stopOwner()
	var client *sharedOwnerClient
	var err error
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		client, err = openSharedOwner(ctx, req)
		if err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("owner socket: %v", err)
	}
	defer client.close()
	created, err := client.request("thread/start", map[string]any{"cwd": home, "approvalPolicy": "on-request", "sandbox": "read-only", "persistExtendedHistory": true})
	if err != nil {
		t.Fatal(err)
	}
	req.ResumeSessionID = stringField(mapField(created, "thread"), "id")
	if req.ResumeSessionID == "" {
		t.Fatal("no native thread ID")
	}
	_, err = client.request("turn/start", map[string]any{"threadId": req.ResumeSessionID, "input": []map[string]any{{"type": "text", "text": "Reply OK only."}}})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		history, readErr := client.request("thread/turns/list", map[string]any{"threadId": req.ResumeSessionID, "itemsView": "full"})
		turns, _ := history["data"].([]any)
		if readErr == nil && len(turns) == 1 && sharedTurnFinished(turns[0].(map[string]any)) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("initial native turn did not finish: %v", readErr)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if connectionFailures > 0 {
		companion.start(t, ctx, client, home, req.ResumeSessionID)
	}
	spawn, err := BuildStart(req, StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	driver, err := NewProtocolDriver(req)
	if err != nil {
		t.Fatal(err)
	}
	if ownerExits {
		driver.(*protocolDriver).startSharedOwner = func(context.Context, agentbridge.StartRequest, string, string) error {
			stopOwner()
			return errSharedOwnerConnect
		}
	}
	if loseAcknowledgement {
		driver.(*protocolDriver).startSharedOwner = func(ctx context.Context, req agentbridge.StartRequest, threadID, submissionID string) error {
			if err := startSharedOwner(ctx, req, threadID, submissionID); err != nil {
				return err
			}
			// The real owner has consumed the queue entry. Model the response
			// being lost before Riido can confirm the returned turn identity.
			return errSharedOwnerUnconfirmed
		}
	}
	if connectionFailures > 0 {
		driver.(*protocolDriver).startSharedOwner = func(ctx context.Context, req agentbridge.StartRequest, threadID, submissionID string) error {
			if connectionFailures > 0 {
				connectionFailures--
				return errSharedOwnerConnect
			}
			return startSharedOwner(ctx, req, threadID, submissionID)
		}
	}
	sess, err := session.Start(ctx, session.Config{
		TaskID: req.TaskID, RuntimeID: "codex", Adapter: integrationAdapter{}, Process: processexec.New(),
		Spawn: processCommandFromStart(spawn), Request: req, ProtocolDriver: driver,
		SemanticIdle: 4 * time.Second, HardTimeout: 15 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	go drainCodexIntegrationEvents(sess)
	result := <-sess.Result()
	if result.Status != agentbridge.ResultCompleted || result.SessionID != req.ResumeSessionID || strings.TrimSpace(result.Output) != "OK" {
		t.Fatalf("queued follow-up did not complete on same native thread: %+v", result)
	}
	wantCalls := int32(2)
	if companion.threadID != "" {
		// Keep the other conversation active until the recovered request has
		// finished and its detached observer has torn down.
		companion.complete(t, ctx, client)
		wantCalls++
		if connectionFailures != 0 {
			t.Fatal("follow-up did not exercise both connection failures")
		}
	}
	if modelCalls.Load() != wantCalls {
		t.Fatalf("follow-up duplicated: %d model requests", modelCalls.Load())
	}
	if ownerExits {
		return
	}
	// The owner's connection survives observer teardown, and its policy did not
	// inherit the detached Riido child's full-access launch configuration.
	resumed, err := client.request("thread/resume", map[string]any{"threadId": req.ResumeSessionID})
	if err != nil {
		t.Fatal(err)
	}
	if resumed["approvalPolicy"] != "on-request" || stringField(mapField(resumed, "sandbox"), "type") != "readOnly" {
		t.Fatalf("owner execution policy changed: approval=%v sandbox=%v", resumed["approvalPolicy"], resumed["sandbox"])
	}
	history, err := client.request("thread/turns/list", map[string]any{"threadId": req.ResumeSessionID, "itemsView": "full"})
	if err != nil || len(history["data"].([]any)) != 2 {
		t.Fatalf("follow-up duplicated or missing: %v %v", history, err)
	}
}

// A held model response keeps a second conversation genuinely executing while
// the first conversation reconnects. Both threads belong to the same owner.
type nativeSharedCompanion struct {
	started  chan struct{}
	release  chan struct{}
	once     sync.Once
	threadID string
	turnID   string
}

type nativeSharedRequester interface {
	request(string, map[string]any) (map[string]any, error)
}

const nativeSharedCompanionPrompt = "Keep the companion conversation running."

func newNativeSharedCompanion() *nativeSharedCompanion {
	return &nativeSharedCompanion{started: make(chan struct{}, 1), release: make(chan struct{})}
}

func (c *nativeSharedCompanion) unblock() { c.once.Do(func() { close(c.release) }) }

func (c *nativeSharedCompanion) respond(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	isCompanion := strings.Contains(string(body), nativeSharedCompanionPrompt)
	if isCompanion {
		select {
		case c.started <- struct{}{}:
		default:
		}
		select {
		case <-c.release:
		case <-r.Context().Done():
			return
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	response := nativeSharedModelResponse
	if isCompanion {
		response = strings.ReplaceAll(response, "OK", "COMPANION")
	}
	_, _ = io.WriteString(w, response)
}

func (c *nativeSharedCompanion) start(t *testing.T, ctx context.Context, client nativeSharedRequester, cwd, originalID string) {
	t.Helper()
	created, err := client.request("thread/start", map[string]any{"cwd": cwd, "approvalPolicy": "on-request", "sandbox": "read-only", "persistExtendedHistory": true})
	if err != nil {
		t.Fatal(err)
	}
	c.threadID = stringField(mapField(created, "thread"), "id")
	if c.threadID == "" || c.threadID == originalID {
		t.Fatal("companion must use a distinct native thread")
	}
	started, err := client.request("turn/start", map[string]any{"threadId": c.threadID, "input": []map[string]any{{"type": "text", "text": nativeSharedCompanionPrompt}}})
	if err != nil {
		t.Fatal(err)
	}
	c.turnID = stringField(mapField(started, "turn"), "id")
	if c.turnID == "" {
		t.Fatal("no companion turn ID")
	}
	select {
	case <-c.started:
	case <-ctx.Done():
		t.Fatal("companion model request did not start", ctx.Err())
	}
	c.assertActive(t, client)
}

func (c *nativeSharedCompanion) turn(t *testing.T, client nativeSharedRequester) map[string]any {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; {
		history, err := client.request("thread/turns/list", map[string]any{"threadId": c.threadID, "itemsView": "full"})
		turns, _ := history["data"].([]any)
		if err != nil || len(turns) > 1 || time.Now().After(deadline) {
			t.Fatalf("companion turn duplicated, missing or owner unavailable: %v %v", history, err)
		}
		if len(turns) == 1 {
			turn, _ := turns[0].(map[string]any)
			if stringField(turn, "id") != c.turnID {
				t.Fatalf("companion turn identity changed: %v", turn)
			}
			return turn
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (c *nativeSharedCompanion) assertActive(t *testing.T, client nativeSharedRequester) {
	t.Helper()
	turn := c.turn(t, client)
	// Disk-backed reads may provisionally label a running turn interrupted;
	// a completion timestamp is authoritative. complete verifies final status.
	if turn["completedAt"] != nil {
		t.Fatalf("companion was interrupted during reconnect: %v", turn)
	}
}

func (c *nativeSharedCompanion) complete(t *testing.T, ctx context.Context, client nativeSharedRequester) {
	t.Helper()
	c.assertActive(t, client)
	c.unblock()
	for deadline := time.Now().Add(5 * time.Second); ; {
		turn := c.turn(t, client)
		if sharedTurnFinished(turn) {
			items, _ := turn["items"].([]any)
			if stringField(turn, "status") != "completed" || strings.TrimSpace(finalAnswer(items)) != "COMPANION" {
				t.Fatalf("companion did not complete normally: %v", turn)
			}
			return
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			t.Fatal("companion did not finish after reconnect", ctx.Err())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

const nativeSharedModelResponse = `event: response.created
data: {"type":"response.created","response":{"id":"fixture","object":"response","status":"in_progress","output":[]}}

event: response.output_item.added
data: {"type":"response.output_item.added","output_index":0,"item":{"id":"fixture-message","type":"message","role":"assistant","status":"in_progress","content":[]}}

event: response.output_text.delta
data: {"type":"response.output_text.delta","item_id":"fixture-message","output_index":0,"content_index":0,"delta":"OK"}

event: response.output_item.done
data: {"type":"response.output_item.done","output_index":0,"item":{"id":"fixture-message","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"OK","annotations":[]}]}}

event: response.completed
data: {"type":"response.completed","response":{"id":"fixture","object":"response","status":"completed","output":[{"id":"fixture-message","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"OK","annotations":[]}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}}

`
