package userapi

import (
	"encoding/json"
	"testing"
	"time"
)

func TestAgentReadDirectoryScope(t *testing.T) {
	for _, detail := range []bool{false, true} {
		raw := agentPageFixture(1, "0", 1, "")
		if detail {
			raw = []byte(`{"agent":` + agentEntryFixture + `,"fetched_at":"2026-11-01T00:00:00Z","policy_checked":false}`)
		}
		read := func(body []byte) (any, error) {
			r := AgentReader{Client: agentReadFixtureClient{raw: body, status: 200}}
			if detail {
				return r.Show(t.Context(), "workspace", "task", "a")
			}
			return r.List(t.Context(), "workspace", "task", "")
		}
		result, err := read(raw)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(result)
		var directory map[string]any
		if err != nil || json.Unmarshal(data, &directory) != nil || directory["schema_version"] != "riido-developer-reads.v1" || directory["workspace_id"] != "workspace" || directory["task_id"] != "task" || directory["fetched_at"] != "2026-11-01T00:00:00Z" {
			t.Errorf("missing directory context %s", data)
		}
		for _, field := range []string{"workspace_id", "task_id", "schema_version"} {
			fake := append([]byte(`{"`+field+`":"unexpected",`), raw[1:]...)
			if _, err := read(fake); err == nil {
				t.Errorf("accepted untrusted directory metadata %s", field)
			}
		}
	}
}

func TestThreadReadRetainedTotals(t *testing.T) {
	r := ThreadReader{Client: &threadFixtureClient{body: threadHistoryFixture, status: 200}}
	start := time.Now()
	list, err := r.List(t.Context(), "workspace-one", "task-one")
	if err != nil {
		t.Fatal(err)
	}
	show, err := r.Show(t.Context(), "workspace-one", "task-one", "thread-one")
	if err != nil {
		t.Fatal(err)
	}
	for total, value := range map[int]any{1: list, 3: show} {
		b, err := json.Marshal(value)
		var h struct {
			Total     int
			Cursor    *string
			FetchedAt time.Time `json:"fetched_at"`
		}
		if err != nil || json.Unmarshal(b, &h) != nil || h.Total != total || h.Cursor == nil || *h.Cursor != "" || h.FetchedAt.Before(start) || h.FetchedAt.After(time.Now()) {
			t.Errorf("missing read metadata: %#v", h)
		}
	}
}
