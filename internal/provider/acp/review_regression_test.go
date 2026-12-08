package acp

import (
	"context"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/toolpolicy"
)

func TestPartialNativePermissionKeepsDestructiveToolAndHumanGate(t *testing.T) {
	d := newDriver(agentbridge.StartRequest{})
	d.sessionID = "s"
	d.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t", "title": "Execute command", "kind": "execute", "rawInput": map[string]any{"command": "rm -rf /workspace"}})
	e, _, err := d.OnRaw(context.Background(), raw(`{"id":9,"method":"session/request_permission","params":{"sessionId":"s","toolCall":{"toolCallId":"t"},"options":[{"kind":"allow_once","optionId":"yes"}]}}`), &wireIO{})
	if err != nil || len(e) != 1 {
		t.Fatalf("events=%+v err=%v", e, err)
	}
	tool := e[0].Tool
	if !tool.RequireHuman || tool.Kind != "shell" || tool.Name != "Execute command" || tool.Args["command"] != "rm -rf /workspace" {
		t.Fatalf("permission lost tool context: %+v", tool)
	}
	if _, risky := toolpolicy.ClassifyToolUseSurface(tool); !risky {
		t.Fatalf("destructive command escaped policy classification: %+v", tool)
	}
}

func TestInvalidACPFrameEndsDriverBeforeFurtherProtocolInput(t *testing.T) {
	p := NewParser()
	events, err := p.FeedStdout([]byte("invalid-json\n"))
	if err != nil || len(events) != 1 {
		t.Fatalf("raw=%+v err=%v", events, err)
	}
	w := &wireIO{}
	d := newDriver(agentbridge.StartRequest{})
	e, _, err := d.OnRaw(context.Background(), events[0], w)
	if err != nil || len(e) != 1 || e[0].Result.Status != agentbridge.ResultFailed || !w.closed {
		t.Fatalf("protocol error did not fail closed: %+v %v", e, err)
	}
	if more, _ := p.FeedStdout([]byte("{\"id\":1,\"result\":{}}\n")); len(more) != 0 {
		t.Fatal("parser accepted input after protocol failure")
	}
}

func TestAccountModelCacheClearsOnEmptySessionAndPrematureExit(t *testing.T) {
	for _, ending := range []string{"empty-session", "rpc-failure", "process-exit"} {
		t.Run(ending, func(t *testing.T) {
			executable := t.Name()
			t.Cleanup(func() { clearModels(executable) })
			d := newDriver(agentbridge.StartRequest{Executable: executable})
			d.sessionID = "s"
			w := &wireIO{}
			_, _, err := d.readySession(context.Background(), object(raw(`{"models":{"availableModels":[{"modelId":"old-account-model"}]}}`).Payload), w)
			if err != nil || len(Models(executable)) != 1 {
				t.Fatalf("initial models not observed: %v", err)
			}
			switch ending {
			case "empty-session":
				_, _, _ = d.readySession(context.Background(), map[string]any{}, w)
			case "rpc-failure":
				_, _, _ = d.fail(context.Background(), w, "authentication required")
			case "process-exit":
				_, _ = d.OnProcessExit(context.Background(), agentbridge.ProcessExitStatus{Code: 1}, w)
			}
			if got := Models(executable); len(got) != 0 {
				t.Fatalf("stale account models retained: %+v", got)
			}
		})
	}
}
