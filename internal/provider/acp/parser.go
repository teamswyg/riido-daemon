// Package acp implements the shared ACP v1 transport for installed provider CLIs.
package acp

import (
	"bytes"
	"encoding/json"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

const maxFrameBytes = 10 * 1024 * 1024

type parser struct {
	pending []byte
	failed  bool
}

func NewParser() agentbridge.Parser { return &parser{} }
func (p *parser) FeedStdout(b []byte) ([]agentbridge.RawEvent, error) {
	if p.failed {
		return nil, nil
	}
	p.pending = append(p.pending, b...)
	var out []agentbridge.RawEvent
	for {
		i := bytes.IndexByte(p.pending, '\n')
		if i < 0 {
			break
		}
		if i > maxFrameBytes {
			return p.protocolError(out, "ACP frame exceeds limit")
		}
		line := bytes.TrimSpace(p.pending[:i])
		p.pending = p.pending[i+1:]
		if len(line) == 0 {
			continue
		}
		var frame map[string]any
		if err := json.Unmarshal(line, &frame); err != nil {
			return p.protocolError(out, "invalid ACP JSON frame")
		}
		out = append(out, agentbridge.RawEvent{Source: agentbridge.RawSourceStdout, Type: "acp", Payload: frame})
	}
	if len(p.pending) > maxFrameBytes {
		return p.protocolError(out, "ACP frame exceeds limit")
	}
	return out, nil
}

func (p *parser) FeedStderr(b []byte) ([]agentbridge.RawEvent, error) {
	return []agentbridge.RawEvent{{Source: agentbridge.RawSourceStderr, Type: "stderr", Bytes: append([]byte(nil), b...)}}, nil
}

func (p *parser) Close() ([]agentbridge.RawEvent, error) {
	if len(bytes.TrimSpace(p.pending)) == 0 {
		return nil, nil
	}
	return p.FeedStdout([]byte{'\n'})
}
func object(v any) map[string]any           { m, _ := v.(map[string]any); return m }
func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }
func frame(id any, method string, params any) ([]byte, error) {
	b, e := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return append(b, '\n'), e
}

func (p *parser) protocolError(prior []agentbridge.RawEvent, message string) ([]agentbridge.RawEvent, error) {
	p.failed = true
	p.pending = nil
	return append(prior, agentbridge.RawEvent{Source: agentbridge.RawSourceStdout, Type: "protocol_error", Payload: map[string]any{"message": message}}), nil
}
