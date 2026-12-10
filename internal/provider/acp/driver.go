package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

type permission struct {
	id          any
	allow, deny string
}
type driver struct {
	provider      string
	output        strings.Builder
	expectedID    int
	tools         map[string]agentbridge.ToolRef
	toolRunning   map[string]bool
	req           agentbridge.StartRequest
	sessionID     string
	pending       map[string]permission
	started, done bool
}

func newDriver(req agentbridge.StartRequest) *driver {
	return &driver{req: req, pending: map[string]permission{}, expectedID: 1, tools: map[string]agentbridge.ToolRef{}, toolRunning: map[string]bool{}}
}

func (d *driver) OnStart(ctx context.Context, io agentbridge.ProtocolIO) error {
	if d.started {
		return nil
	}
	d.started = true
	return send(ctx, io, 1, "initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}, "clientInfo": map[string]string{"name": "riido", "version": "1"}})
}

func send(ctx context.Context, io agentbridge.ProtocolIO, id any, method string, params any) error {
	b, err := frame(id, method, params)
	if err != nil {
		return err
	}
	return io.WriteStdin(ctx, b)
}

func (d *driver) OnRaw(ctx context.Context, raw agentbridge.RawEvent, io agentbridge.ProtocolIO) ([]agentbridge.Event, []agentbridge.Command, error) {
	if raw.Source == agentbridge.RawSourceStderr {
		return []agentbridge.Event{{Kind: agentbridge.EventLog, Text: string(raw.Bytes)}}, nil, nil
	}
	if d.done {
		return nil, nil, nil
	}
	if raw.Type == "protocol_error" {
		return d.fail(ctx, io, str(raw.Payload, "message"))
	}
	p := raw.Payload
	if method := str(p, "method"); method != "" {
		return d.notification(ctx, p, io)
	}
	id, _ := p["id"].(float64)
	if id < 1 || id > 4 {
		return nil, nil, nil
	}
	if e := object(p["error"]); e != nil {
		if isACPAuthError(e) {
			return d.fail(ctx, io, d.provider+" "+ACPAuthRequiredMessage)
		}
		return d.fail(ctx, io, fmt.Sprintf("ACP request failed (%v): %s", e["code"], str(e, "message")))
	}
	if int(id) != d.expectedID {
		return d.fail(ctx, io, "unexpected ACP response order")
	}
	d.expectedID++
	result := object(p["result"])
	if result == nil {
		return d.fail(ctx, io, "ACP response has no result")
	}
	switch int(id) {
	case 1:
		if result["protocolVersion"] != float64(1) {
			return d.fail(ctx, io, "unsupported ACP protocol version")
		}
		method := "session/new"
		params := map[string]any{"cwd": d.req.Cwd, "mcpServers": []any{}}
		if d.req.ResumeSessionID != "" {
			if object(result["agentCapabilities"])["loadSession"] != true {
				return d.fail(ctx, io, "ACP provider cannot load the bound session")
			}
			method = "session/load"
			params["sessionId"] = d.req.ResumeSessionID
		}
		return nil, nil, send(ctx, io, 2, method, params)
	case 2:
		d.sessionID = str(result, "sessionId")
		if d.req.ResumeSessionID != "" {
			if d.sessionID != "" && d.sessionID != d.req.ResumeSessionID {
				return d.fail(ctx, io, "ACP resumed session identity mismatch")
			}
			d.sessionID = d.req.ResumeSessionID
		}
		if d.sessionID == "" {
			return d.fail(ctx, io, "ACP provider did not identify its session")
		}
		return d.readySession(ctx, result, io)
	case 4:
		return nil, nil, d.sendPrompt(ctx, io)
	case 3:
		if d.provider == "copilot" && strings.HasPrefix(d.output.String(), "Error: You are not authorized to use this Copilot feature,") {
			return d.fail(ctx, io, "Copilot account or organization policy does not authorize this feature")
		}
		status := agentbridge.ResultCompleted
		switch str(result, "stopReason") {
		case "end_turn":
		case "max_tokens", "max_turn_requests":
			return d.fail(ctx, io, "ACP execution reached a provider limit before completing")
		case "cancelled":
			status = agentbridge.ResultCancelled
		default:
			return d.fail(ctx, io, "ACP prompt ended without a supported stop reason")
		}
		d.done = true
		_ = io.CloseStdin(ctx)
		return []agentbridge.Event{{Kind: agentbridge.EventResult, Result: agentbridge.Result{Status: status, SessionID: d.sessionID}}}, nil, nil
	}
	return nil, nil, nil
}

func (d *driver) fail(ctx context.Context, io agentbridge.ProtocolIO, message string) ([]agentbridge.Event, []agentbridge.Command, error) {
	d.done = true
	clearModels(d.req.Executable)
	_ = io.CloseStdin(ctx)
	return []agentbridge.Event{{Kind: agentbridge.EventResult, Result: agentbridge.Result{Status: agentbridge.ResultFailed, Error: message, SessionID: d.sessionID}}}, nil, nil
}

func (d *driver) OnProcessExit(_ context.Context, status agentbridge.ProcessExitStatus, _ agentbridge.ProtocolIO) ([]agentbridge.Event, error) {
	if d.done {
		return nil, nil
	}
	d.done = true
	clearModels(d.req.Executable)
	return []agentbridge.Event{{Kind: agentbridge.EventResult, Result: agentbridge.Result{Status: agentbridge.ResultFailed, SessionID: d.sessionID, Error: fmt.Sprintf("ACP process exited before prompt result (exit %d)", status.Code)}}}, nil
}

func (d *driver) OnClose(_ context.Context, _ agentbridge.ProtocolIO) error {
	clear(d.pending)
	return nil
}

func (d *driver) OnTerminate(ctx context.Context, io agentbridge.ProtocolIO) (bool, error) {
	if d.done || d.sessionID == "" {
		return false, nil
	}
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]string{"sessionId": d.sessionID}})
	if err != nil {
		return false, err
	}
	return d.expectedID == 3, io.WriteStdin(ctx, append(b, '\n'))
}
