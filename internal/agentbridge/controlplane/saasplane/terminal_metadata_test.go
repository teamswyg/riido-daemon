package saasplane

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	assignmentcontract "github.com/teamswyg/riido-contracts/assignment"
	"github.com/teamswyg/riido-contracts/metadatakeys"
	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/executionproof"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
	"github.com/teamswyg/riido-daemon/internal/process"
	"github.com/teamswyg/riido-daemon/internal/provider/codex"
)

func TestPlaneCompleteTaskReportsBlockedFailureMetadata(t *testing.T) {
	agent := AgentBinding{AgentID: "orchard-agent", RuntimeProvider: codex.Name}
	plane, fake := newTerminalMetadataPlane(t, agent)
	fake.enqueue(assignmentcontract.Assignment{
		ID:              "asn-blocked",
		TaskID:          "task-blocked",
		AgentID:         agent.AgentID,
		RuntimeProvider: "codex",
		Prompt:          "remove generated files",
		State:           assignmentcontract.AssignmentQueued,
		LeaseToken:      "lease-blocked",
	})
	req, err := plane.ClaimTask(context.Background(), RuntimeIDForAgent("orchard-daemon", agent))
	if err != nil {
		t.Fatalf("ClaimTask: %v", err)
	}
	if req == nil {
		t.Fatal("ClaimTask returned no assignment")
	}
	if err := plane.CompleteTask(context.Background(), req.ID, agentbridge.Result{
		Status: agentbridge.ResultBlocked,
		Error:  "approval_timeout: no headless approval path",
	}); err != nil {
		t.Fatalf("CompleteTask: %v", err)
	}

	last := fake.events[len(fake.events)-1]
	if last.EventType != assignmentcontract.EventAssignmentFailed ||
		last.State != assignmentcontract.AssignmentFailed ||
		last.Message != "approval_timeout: no headless approval path" {
		t.Fatalf("blocked terminal event = %+v", last)
	}
	if got := last.Metadata[metadatakeys.AssignmentResultStatus.String()]; got != string(agentbridge.ResultBlocked) {
		t.Fatalf("result status metadata = %q", got)
	}
	if got := last.Metadata[metadatakeys.AssignmentFailureCategory.String()]; got != "provider_blocked" {
		t.Fatalf("failure category metadata = %q", got)
	}
	if got := last.Metadata[metadatakeys.AssignmentEventKey.String()]; got == "" {
		t.Fatalf("assignment event key metadata missing: %+v", last.Metadata)
	}
}

func TestPlaneClaimedAssignmentSemanticIdle(t *testing.T) {
	for _, mode := range []string{"semantic activity", "completed recovery", "running recovery", "progress during recovery", "silent provider", "exhausted running grace", "diagnostic noise"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				run := startAssignmentIdleRun(t)
				started := time.Now()
				want := agentbridge.ResultCompleted
				switch mode {
				case "semantic activity":
					// Exceed the original idle deadline using real owned command
					// output, which must not appear as an assistant answer.
					for range 3 {
						time.Sleep(3 * assignmentIdleBudget / 4)
						run.activity(t)
						synctest.Wait()
						run.assertExecuting(t)
					}
					run.complete(t)
				case "diagnostic noise":
					for range 3 {
						time.Sleep(assignmentIdleBudget / 4)
						run.child.EmitStderr([]byte("fictional transport heartbeat\n"))
						synctest.Wait()
					}
					// Transport noise cannot defer the first idle read.
					fallthrough
				default:
					id := run.receiveRPC(t, "thread/read")
					if elapsed := time.Since(started); elapsed != assignmentIdleBudget {
						t.Fatalf("first idle read after %s, want %s", elapsed, assignmentIdleBudget)
					}
					switch mode {
					case "completed recovery":
						run.replyTurn(t, id, "completed")
					case "running recovery":
						run.replyTurn(t, id, "inProgress")
						synctest.Wait()
						time.Sleep(3 * assignmentIdleBudget / 4)
						run.assertExecuting(t)
						run.complete(t)
					case "progress during recovery":
						run.activity(t)
						synctest.Wait()
						// This empty reply belonged to the superseded idle read.
						run.reply(t, id, map[string]any{})
						synctest.Wait()
						time.Sleep(3 * assignmentIdleBudget / 4)
						run.assertExecuting(t)
						run.complete(t)
					case "exhausted running grace":
						run.replyTurn(t, id, "inProgress")
						id = run.receiveRPC(t, "thread/read")
						run.replyTurn(t, id, "inProgress")
						want = agentbridge.ResultTimeout
					default:
						// No read response: the bounded recovery must expire.
						want = agentbridge.ResultTimeout
					}
				}
				run.assertTerminal(t, want)
			})
		})
	}
}

func (r assignmentIdleRun) activity(t *testing.T) {
	t.Helper()
	r.notify(t, "item/commandExecution/outputDelta", map[string]any{
		"threadId": "orchard-session", "turnId": "orchard-turn", "itemId": "inventory-command", "delta": "inspected another row\n",
	})
}

func (r assignmentIdleRun) replyTurn(t *testing.T, id any, status string) {
	t.Helper()
	r.reply(t, id, map[string]any{"thread": map[string]any{"id": "orchard-session", "turns": []any{assignmentIdleTurn(status)}}})
}

func (r assignmentIdleRun) assertExecuting(t *testing.T) {
	t.Helper()
	select {
	case res := <-r.handle.Result():
		t.Fatalf("active assignment terminated: %+v", res)
	case <-r.child.KillRecv():
		t.Fatal("active provider was killed")
	case wire := <-r.child.StdinRecv():
		t.Fatalf("unexpected protocol request before the refreshed idle deadline: %s", wire)
	default:
	}
}

func (r assignmentIdleRun) assertTerminal(t *testing.T, want agentbridge.ResultStatus) {
	t.Helper()
	var res agentbridge.Result
	select {
	case res = <-r.handle.Result():
	case <-time.After(4 * time.Second):
		t.Fatal("assignment did not terminate within the idle recovery budget")
	}
	if res.Status != want || res.SessionID != "orchard-session" {
		t.Fatalf("result = %+v, want %s in the original session", res, want)
	}
	if want == agentbridge.ResultTimeout && (res.Error != "semantic idle timeout" || res.Output != "") {
		t.Fatalf("idle diagnostic corrupted: %+v", res)
	}
	if want == agentbridge.ResultCompleted && (res.Error != "" || res.Output != "Inventory reviewed") {
		t.Fatalf("recovered answer corrupted: %+v", res)
	}
	if _, ok := <-r.handle.Result(); ok {
		t.Fatal("session published a second result")
	}
	if err := <-r.reported; err != nil {
		t.Fatalf("event reporting: %v", err)
	}
	// Use the original private claim, including after its terminal ACK clears
	// mutable plane state. Repeated delivery must keep the acknowledged result.
	for range 2 {
		if err := r.plane.CompleteTask(r.ctx, r.handle.TaskID, res); err != nil {
			t.Fatalf("terminal delivery: %v", err)
		}
	}
	r.fake.mu.Lock()
	defer r.fake.mu.Unlock()
	var terminal []assignmentcontract.AgentEventRequest
	for _, ev := range r.fake.events {
		if assignmentcontract.IsTerminal(ev.State) {
			terminal = append(terminal, ev)
		}
	}
	if len(terminal) != 1 {
		t.Fatalf("expected one terminal assignment event, got %+v", terminal)
	}
	ev := terminal[0]
	wantState, wantType, message, category := assignmentcontract.AssignmentCompleted, assignmentcontract.EventAssignmentCompleted, "Inventory reviewed", ""
	if want == agentbridge.ResultTimeout {
		wantState, wantType, message, category = assignmentcontract.AssignmentFailed, assignmentcontract.EventAssignmentFailed, "semantic idle timeout", "provider_timeout"
	}
	if ev.AssignmentID != "orchard-assignment" || ev.TaskID != "orchard-task" || ev.ProviderSessionID != "orchard-session" || ev.State != wantState || ev.EventType != wantType || ev.Message != message {
		t.Fatalf("assignment terminal event = %+v", ev)
	}
	if ev.Metadata[metadatakeys.AssignmentResultStatus.String()] != string(want) || ev.Metadata[metadatakeys.AssignmentFailureCategory.String()] != category || ev.Metadata[metadatakeys.AssignmentEventKey.String()] == "" {
		t.Fatalf("assignment terminal metadata = %+v", ev.Metadata)
	}
}

const assignmentIdleBudget = time.Second

// Only process launch/detection are fictional. Parsing, correlation, recovery,
// timeout forwarding and assignment reporting use their production paths.
type assignmentIdleAdapter struct{}

func (assignmentIdleAdapter) Name() string { return codex.Name }
func (assignmentIdleAdapter) Detect(context.Context, agentbridge.DetectEnv) (agentbridge.DetectResult, error) {
	return agentbridge.DetectResult{Available: true, Executable: "fictional-codex", Version: "1.0"}, nil
}
func (assignmentIdleAdapter) BuildStart(agentbridge.StartRequest) (agentbridge.StartCommand, error) {
	return agentbridge.StartCommand{Executable: "fictional-codex"}, nil
}
func (assignmentIdleAdapter) NewParser() agentbridge.Parser { return codex.NewParser() }
func (assignmentIdleAdapter) Translate(raw agentbridge.RawEvent) ([]agentbridge.Event, []agentbridge.Command, error) {
	return codex.Translate(raw)
}
func (assignmentIdleAdapter) BlockedArgs() []string { return codex.BlockedArgs() }
func (assignmentIdleAdapter) NewProtocolDriver(req agentbridge.StartRequest) (agentbridge.ProtocolDriver, error) {
	return codex.NewProtocolDriver(req)
}

// Keep HTTP inside the synctest bubble; no listener or network is needed.
type assignmentIdleTransport struct{ fake *fakeAssignmentServer }

func (tr assignmentIdleTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	recorder := httptest.NewRecorder()
	tr.fake.handle(recorder, req)
	return recorder.Result(), nil
}

type assignmentIdleRun struct {
	ctx      context.Context
	plane    *Plane
	fake     *fakeAssignmentServer
	handle   *runtimeactor.SessionHandle
	child    *process.FakeRunning
	reported <-chan error
}

func newTerminalMetadataPlane(t *testing.T, agent AgentBinding) (*Plane, *fakeAssignmentServer) {
	t.Helper()
	fake := &fakeAssignmentServer{
		t:                   t,
		assignmentsByAgent:  map[string][]assignmentcontract.Assignment{},
		assignmentsByID:     map[string]assignmentcontract.Assignment{},
		requestCounts:       map[string]int{},
		pollRequestsByAgent: map[string][]assignmentcontract.PollRequest{},
	}
	plane, err := New(Config{
		BaseURL:    "http://assignment.invalid",
		DaemonID:   "orchard-daemon",
		DeviceID:   "orchard-device",
		Agents:     []AgentBinding{agent},
		HTTPClient: &http.Client{Transport: assignmentIdleTransport{fake}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(plane.Close)
	return plane, fake
}

func startAssignmentIdleRun(t *testing.T) assignmentIdleRun {
	t.Helper()
	agent := AgentBinding{AgentID: "orchard-agent", RuntimeProvider: codex.Name}
	plane, fake := newTerminalMetadataPlane(t, agent)
	fake.enqueue(assignmentcontract.Assignment{
		ID:              "orchard-assignment",
		TaskID:          "orchard-task",
		AgentID:         agent.AgentID,
		RuntimeProvider: codex.Name,
		Prompt:          "Review the orchard inventory",
		State:           assignmentcontract.AssignmentQueued,
		LeaseToken:      "fictional-lease",
	})
	runtimeID := RuntimeIDForAgent("orchard-daemon", agent)
	req, err := plane.ClaimTask(t.Context(), runtimeID)
	if err != nil || req == nil {
		t.Fatalf("claim: request=%+v err=%v", req, err)
	}
	// These are local execution budgets, not fields supplied by an assignment.
	req.SemanticIdle, req.Timeout = assignmentIdleBudget, 10*time.Second
	ctx := executionproof.ContextWithScope(t.Context(), req.LocalExecutionScope)
	child := process.NewFakeRunning()
	rt, err := runtimeactor.New(runtimeactor.Config{
		RuntimeID:     runtimeID,
		Adapters:      []agentbridge.Adapter{assignmentIdleAdapter{}},
		Process:       &process.Fake{NextRunning: child},
		MaxConcurrent: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := rt.Stop(stopCtx); err != nil {
			t.Error(err)
		}
	})
	handle, err := rt.Submit(ctx, *req)
	if err != nil {
		t.Fatal(err)
	}
	reported := make(chan error, 1)
	go func() {
		var firstErr error
		for ev := range handle.Events() {
			if !ev.LocalOnly {
				if err := plane.ReportEvent(ctx, req.ID, ev); err != nil && firstErr == nil {
					firstErr = err
				}
			}
		}
		reported <- firstErr
	}()
	run := assignmentIdleRun{ctx, plane, fake, handle, child, reported}
	for _, method := range []string{"initialize", "initialized", "thread/start", "turn/start"} {
		id := run.receiveRPC(t, method)
		result := map[string]any{}
		if method == "thread/start" {
			result["thread"] = map[string]any{"id": "orchard-session"}
		}
		if method == "turn/start" {
			result["turn"] = map[string]any{"id": "orchard-turn", "status": "inProgress"}
		}
		if method != "initialized" {
			run.reply(t, id, result)
		}
	}
	synctest.Wait()
	return run
}

func (r assignmentIdleRun) receiveRPC(t *testing.T, method string) any {
	t.Helper()
	select {
	case wire := <-r.child.StdinRecv():
		var request struct {
			ID     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.Unmarshal(wire, &request); err != nil || request.Method != method {
			t.Fatalf("expected %s, got %s (%v)", method, wire, err)
		}
		if method == "thread/read" && (request.Params["threadId"] != "orchard-session" || request.Params["includeTurns"] != true) {
			t.Fatalf("recovery did not read the pinned session: %s", wire)
		}
		return request.ID
	case <-time.After(4 * time.Second):
		t.Fatalf("missing %s request", method)
		return nil
	}
}

func (r assignmentIdleRun) send(t *testing.T, frame map[string]any) {
	t.Helper()
	body, err := json.Marshal(frame)
	if err != nil {
		t.Fatal(err)
	}
	r.child.EmitStdout(append(body, '\n'))
}

func (r assignmentIdleRun) reply(t *testing.T, id any, result map[string]any) {
	t.Helper()
	r.send(t, map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func (r assignmentIdleRun) notify(t *testing.T, method string, params map[string]any) {
	t.Helper()
	r.send(t, map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func assignmentIdleTurn(status string) map[string]any {
	turn := map[string]any{"id": "orchard-turn", "status": status}
	if status == "completed" {
		turn["completedAt"] = 1800000000
		turn["items"] = []any{map[string]any{"id": "answer", "type": "agentMessage", "phase": "final_answer", "text": "Inventory reviewed"}}
	}
	return turn
}

func (r assignmentIdleRun) complete(t *testing.T) {
	t.Helper()
	r.notify(t, "turn/completed", map[string]any{"threadId": "orchard-session", "turn": assignmentIdleTurn("completed")})
}
