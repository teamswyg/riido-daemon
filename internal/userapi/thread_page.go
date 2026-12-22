package userapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"unicode/utf8"
)

const threadPageBytes = 16 << 20

var ErrThreadCursor = errors.New("thread history cursor no longer matches")

type ThreadPage struct {
	Limit, Offset int
	Cursor        string
}

type threadStreamClient interface {
	StreamTaskThreads(context.Context, string, string, func(io.Reader) error) (int, error)
}

// CP returns the entire retained history. Reduce its messages as they arrive,
// then run the same identity, scope, snapshot and shape checks as an unpaged read.
// Never return a page on an invalid suffix, expired login or failed ticket.
func (r ThreadReader) Page(ctx context.Context, workspace, task, id string, page ThreadPage) (any, error) {
	if !ValidThreadReadID(workspace) || !ValidThreadReadID(task) || (id != "" && !ValidThreadReadID(id)) || page.Limit < 1 || page.Limit > 100 || page.Offset < 0 || page.Offset > 1<<24 {
		return nil, ErrInvalidRequest
	}
	client, ok := r.Client.(threadStreamClient)
	if !ok {
		return nil, ErrUnavailable
	}
	p := pageProjection{ThreadPage: page, id: id, remaining: threadPageBytes}
	p.scope = []byte(workspace + "\x00" + task + "\x00" + id + "\x00")
	var raw []byte
	status, err := client.StreamTaskThreads(ctx, workspace, task, func(src io.Reader) error {
		p.src = io.LimitedReader{R: src, N: threadPageBytes + 1}
		p.dec = json.NewDecoder(&p.src)
		data, valid := p.object("threads", p.threads)
		if !valid || p.dec.Decode(new(json.RawMessage)) != io.EOF || p.src.N <= 0 {
			return ErrInvalidResponse
		}
		raw = data
		return nil
	})
	c, err := decodeThreadResponse(raw, status, err, workspace, task)
	if err != nil {
		return nil, err
	}
	return p.result(c, workspace, task)
}

type messageWindow struct {
	count          int
	items          []ThreadMessage
	previous, next string
}
type pageProjection struct {
	ThreadPage
	id        string
	src       io.LimitedReader
	dec       *json.Decoder
	scope     []byte
	remaining int
	counts    []int
	selected  messageWindow
}

func (p *pageProjection) result(c *threadCollection, workspace, task string) (any, error) {
	h := retainedHistory(workspace, task, len(c.Threads))
	list := &ThreadList{RetainedHistory: h, AssignedAgentIDs: c.AssignedAgentIDs, AgentSnapshots: c.AgentSnapshots, Threads: make([]ThreadSummary, 0, len(c.Threads))}
	for i, t := range c.Threads {
		if p.id == "" {
			list.Threads = append(list.Threads, ThreadSummary{ThreadIdentity: t.ThreadIdentity, MessageCount: p.counts[i]})
		} else if t.ThreadID == p.id {
			w := p.selected
			if p.Offset > w.count || p.Cursor != w.previous {
				return nil, ErrThreadCursor
			}
			h.Total = w.count
			next := ""
			if p.Offset+len(w.items) < w.count {
				next = w.next
			}
			h.SetPage(p.Cursor, next)
			t.Messages = w.items
			return &ThreadShow{RetainedHistory: h, Thread: t, AgentSnapshot: c.AgentSnapshots[t.AgentSnapshotID]}, nil
		}
	}
	if p.id != "" {
		return nil, ErrThreadNotRetained
	}
	return list, nil
}

func (p *pageProjection) delim(char json.Delim) bool {
	token, err := p.dec.Token()
	return err == nil && token == char
}

// Keep raw field values so the shared decoder can reject unknown keys,
// nested duplicates and nulls. Track duplicate object keys even when skipped.
func (p *pageProjection) object(special string, read func() (json.RawMessage, bool)) (json.RawMessage, bool) {
	if !p.delim('{') {
		return nil, false
	}
	fields := map[string]json.RawMessage{}
	for p.dec.More() {
		token, err := p.dec.Token()
		key, ok := token.(string)
		p.remaining -= len(key) + 4
		if !ok || err != nil || fields[key] != nil || p.remaining < 0 {
			return nil, false
		}
		var raw json.RawMessage
		if key == special {
			raw, ok = read()
			if !ok {
				return nil, false
			}
		} else {
			if p.dec.Decode(&raw) != nil || !utf8.Valid(raw) {
				return nil, false
			}
			p.remaining -= len(raw)
			if p.remaining < 0 {
				return nil, false
			}
		}
		fields[key] = raw
		p.src.N = threadPageBytes + 1
	}
	if fields[special] == nil || !p.delim('}') {
		return nil, false
	}
	raw, err := json.Marshal(fields)
	return raw, err == nil
}

func (p *pageProjection) threads() (json.RawMessage, bool) {
	if !p.delim('[') {
		return nil, false
	}
	rows := []json.RawMessage{}
	for p.dec.More() {
		var w messageWindow
		row, ok := p.object("messages", func() (json.RawMessage, bool) {
			if !p.messages(&w) {
				return nil, false
			}
			return json.RawMessage("[]"), true
		})
		var t struct {
			ID string `json:"thread_id"`
		}
		if !ok || json.Unmarshal(row, &t) != nil {
			return nil, false
		}
		rows = append(rows, row)
		p.counts = append(p.counts, w.count)
		if p.id != "" && p.id == t.ID {
			p.selected = w
		}
	}
	if !p.delim(']') {
		return nil, false
	}
	raw, err := json.Marshal(rows)
	return raw, err == nil
}

func (p *pageProjection) messages(w *messageWindow) bool {
	if !p.delim('[') {
		return false
	}
	w.items = []ThreadMessage{}
	seen := map[string]bool{}
	hash := sha256.New()
	hash.Write(p.scope)
	token := func(n int) string { return fmt.Sprintf("%d.%x", n, hash.Sum(nil)[:16]) }
	used, ids := 0, 0
	for p.dec.More() {
		p.src.N = threadPageBytes + 1
		var raw json.RawMessage
		if p.dec.Decode(&raw) != nil || len(raw) > threadPageBytes {
			return false
		}
		m, ok := validPageMessage(raw)
		ids += len(m.MessageID)
		if !ok || ids > threadPageBytes || seen[m.MessageID] {
			return false
		}
		seen[m.MessageID] = true
		w.count++
		if p.id == "" || w.next != "" {
			continue
		}
		data, err := json.Marshal(m)
		if err != nil {
			return false
		}
		if w.count > p.Offset && used+len(data) > threadPageBytes {
			if len(w.items) == 0 {
				return false
			}
			w.next = token(w.count - 1)
			continue
		}
		hash.Write(data)
		if w.count == p.Offset {
			w.previous = token(w.count)
		}
		if w.count > p.Offset {
			used += len(data)
			w.items = append(w.items, m)
			if len(w.items) == p.Limit {
				w.next = token(w.count)
			}
		}
	}
	return p.delim(']')
}

func validPageMessage(raw []byte) (ThreadMessage, bool) {
	var m ThreadMessage
	if !utf8.Valid(raw) || !uniqueThreadJSON(json.NewDecoder(bytes.NewReader(raw)), 4) || !threadJSONShape(raw, reflect.TypeFor[ThreadMessage]()) || json.Unmarshal(raw, &m) != nil {
		return m, false
	}
	return m, m.MessageID != "" && (m.Role == "user" || m.Role == "agent" || m.Role == "progress")
}
