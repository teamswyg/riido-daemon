package userauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrBriefVersion = errors.New("brief version conflict")

type RunEntry struct {
	Kind     string `json:"kind"`
	SourceID string `json:"source_id"`
	Text     string `json:"text"`
}
type RunInput struct {
	RunID     string     `json:"run_id"`
	Title     string     `json:"title,omitempty"`
	IfVersion *int       `json:"if_version,omitempty"`
	Entries   []RunEntry `json:"entries,omitempty"`
}
type RunSource struct {
	RunEntry
	Stamp string `json:"source_version"`
}
type RunStep struct {
	ID      string    `json:"id"`
	RunID   string    `json:"run_id"`
	Title   string    `json:"title"`
	State   string    `json:"state"`
	Updated time.Time `json:"updated_at"`
}
type RunView struct {
	RunID    string      `json:"run_id"`
	Version  int         `json:"version"`
	Entries  []RunSource `json:"entries"`
	Stale    []string    `json:"stale_sources"`
	Steps    []RunStep   `json:"steps"`
	ObjectID string      `json:"object_id,omitempty"`
}

func (r RunInput) Valid(action string) bool {
	if !threadReadID(r.RunID) {
		return false
	}
	switch action {
	case "run-step-start", "run-step-done":
		return strings.TrimSpace(r.Title) != "" && utf8.ValidString(r.Title) && len(r.Title) <= 240 && r.IfVersion == nil && r.Entries == nil
	case "run-brief-put":
		if r.Title != "" || r.IfVersion == nil || *r.IfVersion < 0 || len(r.Entries) > 24 {
			return false
		}
		n := 0
		seen := map[string]bool{}
		for _, e := range r.Entries {
			key := e.SourceID + "\x00" + e.Kind
			if seen[key] || !threadReadID(e.SourceID) || (e.Kind != "decision" && e.Kind != "inference") || strings.TrimSpace(e.Text) == "" || !utf8.ValidString(e.Text) || len(e.Text) > 2048 {
				return false
			}
			seen[key] = true
			n += len(e.Text)
		}
		return n <= 8192
	}
	return false
}

func DecodeRunView(raw []byte) (RunView, error) {
	var v RunView
	if json.Unmarshal(raw, &v) != nil || !threadReadID(v.RunID) || v.Version < 0 || v.Entries == nil || v.Stale == nil || v.Steps == nil {
		return RunView{}, failure("INVALID_RESPONSE")
	}
	if len(v.Stale)+len(v.Entries) > 24 || len(v.Steps) > 64 {
		return RunView{}, failure("INVALID_RESPONSE")
	}
	input := RunInput{RunID: v.RunID, IfVersion: &v.Version}
	for _, entry := range v.Entries {
		if !deviceLinkDigest(entry.Stamp) {
			return RunView{}, failure("INVALID_RESPONSE")
		}
		input.Entries = append(input.Entries, entry.RunEntry)
	}
	if !input.Valid("run-brief-put") {
		return RunView{}, failure("INVALID_RESPONSE")
	}
	for _, id := range v.Stale {
		if !threadReadID(id) {
			return RunView{}, failure("INVALID_RESPONSE")
		}
	}
	for _, step := range v.Steps {
		if !deviceLinkDigest(step.ID) || step.RunID != v.RunID || step.Updated.IsZero() || (step.State != "started" && step.State != "done") || !(RunInput{RunID: v.RunID, Title: step.Title}).Valid("run-step-start") {
			return RunView{}, failure("INVALID_RESPONSE")
		}
	}
	return v, nil
}

func (c *Client) WriteRunRecord(ctx context.Context, g Credential, t SessionWrite, actor string, in RunInput) (RunView, error) {
	if !in.Valid(t.Action) || !ValidSessionWriteOperation("heartbeat", t.Key, t.LeaseID) {
		return RunView{}, failure("UNSAFE_REQUEST")
	}
	content, err := json.Marshal(in)
	if err != nil {
		return RunView{}, err
	}
	hash := sha256.Sum256(content)
	t.ContentDigest = hex.EncodeToString(hash[:])
	ticket, err := c.exchangeSessionTicket(ctx, g, t, actor, "")
	if err != nil {
		return RunView{}, err
	}
	body, err := json.Marshal(struct {
		SessionWrite
		Input RunInput `json:"input"`
	}{t, in})
	if err != nil {
		return RunView{}, err
	}
	raw, status, err := c.postSessionWriteLimited(ctx, taskControlPlaneOrigin(c.config.Resource)+"/v1/cli/run-record", ticket, body, 128<<10)
	if err != nil {
		return RunView{}, err
	}
	if status == http.StatusConflict {
		var v struct {
			Error   string          `json:"error"`
			Current json.RawMessage `json:"current"`
		}
		if json.Unmarshal(raw, &v) == nil && v.Error == "BRIEF_VERSION_CONFLICT" {
			current, err := DecodeRunView(v.Current)
			if err != nil || current.RunID != in.RunID {
				return RunView{}, failure("INVALID_RESPONSE")
			}
			return current, ErrBriefVersion
		}
		if v.Error == "LEASE_LOST" {
			return RunView{}, failure("LEASE_LOST")
		}
		return RunView{}, failure("SESSION_CONFLICT")
	}
	if status == http.StatusNotFound {
		return RunView{}, failure("SESSION_TARGET_NOT_FOUND")
	}
	if status == http.StatusForbidden || status == http.StatusUnauthorized {
		return RunView{}, failure("SESSION_NOT_AUTHORIZED")
	}
	if status != http.StatusOK {
		return RunView{}, failure("RUN_UNAVAILABLE")
	}
	v, err := DecodeRunView(raw)
	if err != nil || v.RunID != in.RunID || !deviceLinkDigest(v.ObjectID) {
		return RunView{}, failure("INVALID_RESPONSE")
	}
	return v, nil
}
