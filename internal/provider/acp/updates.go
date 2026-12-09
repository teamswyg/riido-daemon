package acp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/toolargs"
)

func (d *driver) notification(ctx context.Context, p map[string]any, io agentbridge.ProtocolIO) ([]agentbridge.Event, []agentbridge.Command, error) {
	params := object(p["params"])
	if str(params, "sessionId") != d.sessionID || d.sessionID == "" {
		if id, ok := p["id"]; ok {
			return nil, nil, replyError(ctx, io, id, "unbound ACP session")
		}
		return nil, nil, nil
	}
	switch str(p, "method") {
	case "session/request_permission":
		return d.requestPermission(p, params)
	case "session/update":
		return d.update(object(params["update"])), nil, nil
	default:
		if id, ok := p["id"]; ok {
			return nil, nil, replyError(ctx, io, id, "unsupported client operation")
		}
	}
	return nil, nil, nil
}

func replyError(ctx context.Context, io agentbridge.ProtocolIO, id any, message string) error {
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32601, "message": message}})
	if err != nil {
		return err
	}
	return io.WriteStdin(ctx, append(b, '\n'))
}

func (d *driver) update(u map[string]any) []agentbridge.Event {
	switch str(u, "sessionUpdate") {
	case "agent_thought_chunk":
		c := object(u["content"])
		if str(c, "type") == "text" && str(c, "text") != "" {
			return []agentbridge.Event{{Kind: agentbridge.EventSemanticActivity}}
		}
	case "agent_message_chunk":
		c := object(u["content"])
		if str(c, "type") == "text" {
			text := str(c, "text")
			if d.output.Len() < 4096 {
				remaining := 4096 - d.output.Len()
				if len(text) > remaining {
					d.output.WriteString(text[:remaining])
				} else {
					d.output.WriteString(text)
				}
			}
			return []agentbridge.Event{{Kind: agentbridge.EventTextDelta, Text: text}}
		}
	case "tool_call", "tool_call_update":
		id := str(u, "toolCallId")
		if id == "" {
			return nil
		}
		tool := d.tools[id]
		tool.ID = id
		if name := str(u, "title"); name != "" {
			tool.Name = name
		}
		if kind := str(u, "kind"); kind != "" {
			tool.Kind = policyToolKind(kind)
		}
		if input, ok := u["rawInput"]; ok {
			tool.Args = toolargs.FromValue(input)
		}
		d.tools[id] = tool
		kind := agentbridge.EventToolCallDelta
		switch str(u, "status") {
		case "completed":
			kind = agentbridge.EventToolCallCompleted
			delete(d.tools, id)
			delete(d.toolRunning, id)
		case "failed":
			kind = agentbridge.EventToolCallFailed
			delete(d.tools, id)
			delete(d.toolRunning, id)
		case "in_progress":
			if !d.toolRunning[id] {
				kind = agentbridge.EventToolCallStarted
				d.toolRunning[id] = true
			}
		default:
			return nil
		}
		return []agentbridge.Event{{Kind: kind, Tool: tool}}
	}
	return nil
}

func (d *driver) requestPermission(p, params map[string]any) ([]agentbridge.Event, []agentbridge.Command, error) {
	id, ok := p["id"]
	if !ok {
		return nil, nil, fmt.Errorf("ACP permission request has no id")
	}
	keyBytes, err := json.Marshal(id)
	if err != nil {
		return nil, nil, fmt.Errorf("encode ACP permission id: %w", err)
	}
	key := string(keyBytes)
	if _, exists := d.pending[key]; exists {
		return nil, nil, fmt.Errorf("duplicate ACP permission request")
	}
	perm := permission{id: id}
	opts, _ := params["options"].([]any)
	for _, v := range opts {
		o := object(v)
		switch str(o, "kind") {
		case "allow_once":
			perm.allow = str(o, "optionId")
		case "reject_once":
			perm.deny = str(o, "optionId")
		}
	}
	d.pending[key] = perm
	t := object(params["toolCall"])
	tool := d.tools[str(t, "toolCallId")]
	tool.ID = str(t, "toolCallId")
	if name := str(t, "title"); name != "" {
		tool.Name = name
	}
	if kind := str(t, "kind"); kind != "" {
		tool.Kind = policyToolKind(kind)
	}
	if input, ok := t["rawInput"]; ok {
		tool.Args = toolargs.FromValue(input)
	}
	tool.ProviderRequestID = key
	tool.RequireHuman = true
	tool.ContinueAfterRejection = true
	if tool.ID == "" {
		tool.ID = key
	}
	return []agentbridge.Event{{Kind: agentbridge.EventToolApprovalNeeded, Tool: tool}}, nil, nil
}

func (d *driver) BuildProviderInput(cmd agentbridge.Command) ([]byte, error) {
	p, ok := d.pending[cmd.ProviderRequestID]
	if !ok {
		return nil, fmt.Errorf("ACP permission request not pending")
	}
	var selected string
	switch cmd.Kind {
	case agentbridge.CommandApproveTool:
		selected = p.allow
	case agentbridge.CommandRejectTool:
		selected = p.deny
	default:
		return nil, fmt.Errorf("unsupported ACP permission command")
	}
	outcome := map[string]string{"outcome": "cancelled"}
	if selected != "" {
		outcome = map[string]string{"outcome": "selected", "optionId": selected}
	}
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": p.id, "result": map[string]any{"outcome": outcome}})
	if err == nil {
		delete(d.pending, cmd.ProviderRequestID)
	}
	return append(b, '\n'), err
}

func policyToolKind(kind string) string {
	switch kind {
	case "execute":
		return "shell"
	case "read":
		return "read_file"
	case "edit":
		return "edit"
	case "delete":
		return "delete"
	case "fetch":
		return "web_fetch"
	}
	return kind
}
