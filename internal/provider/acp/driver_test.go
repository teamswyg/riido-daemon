package acp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

type wireIO struct {
	frames []map[string]any
	closed bool
}

func (w *wireIO) WriteStdin(_ context.Context, b []byte) error {
	var f map[string]any
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	w.frames = append(w.frames, f)
	return nil
}
func (w *wireIO) CloseStdin(context.Context) error { w.closed = true; return nil }
func raw(v string) agentbridge.RawEvent {
	var p map[string]any
	_ = json.Unmarshal([]byte(v), &p)
	return agentbridge.RawEvent{Source: agentbridge.RawSourceStdout, Payload: p}
}

func TestHandshakeResumeAndCompletion(t *testing.T) {
	d := newDriver(agentbridge.StartRequest{Cwd: "/workspace", Prompt: "hello", ResumeSessionID: "exact-session"})
	w := &wireIO{}
	ctx := context.Background()
	if err := d.OnStart(ctx, w); err != nil {
		t.Fatal(err)
	}
	if w.frames[0]["method"] != "initialize" {
		t.Fatal(w.frames)
	}
	_, _, err := d.OnRaw(ctx, raw(`{"id":1,"result":{"protocolVersion":1,"agentCapabilities":{"loadSession":true}}}`), w)
	if err != nil {
		t.Fatal(err)
	}
	if w.frames[1]["method"] != "session/load" || w.frames[1]["params"].(map[string]any)["sessionId"] != "exact-session" {
		t.Fatal(w.frames)
	}
	ev, _, err := d.OnRaw(ctx, raw(`{"id":2,"result":{}}`), w)
	if err != nil || len(ev) != 1 || ev[0].SessionID != "exact-session" {
		t.Fatalf("%+v %v", ev, err)
	}
	if w.frames[2]["method"] != "session/prompt" {
		t.Fatal(w.frames)
	}
	ev, _, err = d.OnRaw(ctx, raw(`{"id":3,"result":{"stopReason":"end_turn"}}`), w)
	if err != nil || len(ev) != 1 || ev[0].Result.Status != agentbridge.ResultCompleted || !w.closed {
		t.Fatalf("%+v %v", ev, err)
	}
}

func TestResumeFailsClosedWithoutCapability(t *testing.T) {
	d := newDriver(agentbridge.StartRequest{ResumeSessionID: "bound"})
	w := &wireIO{}
	_ = d.OnStart(context.Background(), w)
	e, _, err := d.OnRaw(context.Background(), raw(`{"id":1,"result":{"protocolVersion":1,"agentCapabilities":{}}}`), w)
	if err != nil || len(e) != 1 || e[0].Result.Status != agentbridge.ResultFailed || len(w.frames) != 1 {
		t.Fatalf("%+v %v %+v", e, err, w.frames)
	}
}

func TestPermissionUsesOfferedOnceOptions(t *testing.T) {
	d := newDriver(agentbridge.StartRequest{})
	d.sessionID = "s"
	w := &wireIO{}
	e, _, err := d.OnRaw(context.Background(), raw(`{"id":"req-4","method":"session/request_permission","params":{"sessionId":"s","toolCall":{"toolCallId":"tool-1","title":"shell","kind":"execute"},"options":[{"optionId":"forever","kind":"allow_always"},{"optionId":"once","kind":"allow_once"},{"optionId":"no","kind":"reject_once"}]}}`), w)
	if err != nil || len(e) != 1 || e[0].Kind != agentbridge.EventToolApprovalNeeded {
		t.Fatalf("%+v %v", e, err)
	}
	b, err := d.BuildProviderInput(agentbridge.Command{Kind: agentbridge.CommandApproveTool, ProviderRequestID: e[0].Tool.ProviderRequestID})
	if err != nil {
		t.Fatal(err)
	}
	var f map[string]any
	_ = json.Unmarshal(b, &f)
	o := f["result"].(map[string]any)["outcome"].(map[string]any)
	if o["optionId"] != "once" || f["id"] != "req-4" {
		t.Fatal(f)
	}
	if _, err = d.BuildProviderInput(agentbridge.Command{Kind: agentbridge.CommandApproveTool, ProviderRequestID: e[0].Tool.ProviderRequestID}); err == nil {
		t.Fatal("replayed permission accepted")
	}
}

func TestRejectPermissionAndOtherSession(t *testing.T) {
	d := newDriver(agentbridge.StartRequest{})
	d.sessionID = "s"
	w := &wireIO{}
	e, _, _ := d.OnRaw(context.Background(), raw(`{"method":"session/update","params":{"sessionId":"other","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"secret"}}}}`), w)
	if len(e) != 0 {
		t.Fatal(e)
	}
	e, _, _ = d.OnRaw(context.Background(), raw(`{"id":8,"method":"session/request_permission","params":{"sessionId":"s","toolCall":{"toolCallId":"t","title":"edit"},"options":[{"optionId":"no","kind":"reject_once"}]}}`), w)
	b, err := d.BuildProviderInput(agentbridge.Command{Kind: agentbridge.CommandRejectTool, ProviderRequestID: e[0].Tool.ProviderRequestID})
	if err != nil {
		t.Fatal(err)
	}
	var f map[string]any
	_ = json.Unmarshal(b, &f)
	if f["result"].(map[string]any)["outcome"].(map[string]any)["optionId"] != "no" {
		t.Fatal(f)
	}
}

func TestFragmentedParserAndMalformed(t *testing.T) {
	p := NewParser()
	a, _ := p.FeedStdout([]byte(`{"id":1,`))
	if len(a) != 0 {
		t.Fatal(a)
	}
	a, err := p.FeedStdout(append([]byte(`"result":{}}`), 10))
	if err != nil || len(a) != 1 {
		t.Fatalf("%+v %v", a, err)
	}
	if events, err := p.FeedStdout([]byte("not-json\n")); err != nil || len(events) != 1 || events[0].Type != "protocol_error" {
		t.Fatalf("invalid protocol not terminal: %+v %v", events, err)
	}
}
