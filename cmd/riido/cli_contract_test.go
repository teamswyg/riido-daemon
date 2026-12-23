package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func TestPageCountsPreserveFields(t *testing.T) {
	for _, p := range []struct{ key, rows, n string }{
		{"sections", "[]", "0"},
		{"items", "[{},{}]", "2"},
		{"priorities", `[{"id":"row","score":0,"priority":{"id":"def","priorityName":"a","allocationRatio":0.5,"priorityOrder":0}}]`, "1"},
	} {
		raw := []byte(`{"total":9007199254740993,"` + p.key + `":` + p.rows + `}`)
		var out map[string]json.RawMessage
		if json.Unmarshal(countedPage(raw, p.key), &out) != nil || string(out["count"]) != p.n || string(out["total"]) != "9007199254740993" || string(out[p.key]) != p.rows {
			t.Fatal(out)
		}
	}
}

func TestScopedContextParents(t *testing.T) {
	raw := json.RawMessage(`{"id":"t","updatedAt":"a","milestone":{"id":"m"},"title":"keep"}`)
	w := userapi.Work{ID: "t", UpdatedAt: "b", Milestone: &userapi.WorkParent{ID: "m", Project: &userapi.WorkParent{ID: "p"}}}
	read := func() (userapi.Work, error) { return w, nil }
	if contextParents(&raw, "t", read) == nil {
		t.Fatal("mixed revisions")
	}
	w.UpdatedAt = "a"
	if contextParents(&raw, "t", read) != nil || !strings.Contains(string(raw), `"id":"p"`) || !strings.Contains(string(raw), `"title":"keep"`) {
		t.Fatal(string(raw))
	}
}

func TestScopedContextRepositories(t *testing.T) {
	s := readSelection{include: []string{"repositories"}}
	item := map[string]any{"id": "t", "repositories": []any{"repo"}, "body": "private", "details": "other", "partsStatus": []any{map[string]any{"name": "repositories", "complete": false}}}
	out := map[string]any{"rootId": "t", "works": []any{item}}
	s.selectContext(out)
	if item["repositories"] == nil || item["body"] != nil || item["details"] != nil || out["status"] != "partial" {
		t.Fatal(out)
	}
}
