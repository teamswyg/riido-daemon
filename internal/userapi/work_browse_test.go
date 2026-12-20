package userapi

import (
	"encoding/json"
	"testing"
)

func TestInspectBrowseFiltersAndDigest(t *testing.T) {
	q := InspectRequest{Kind: "browse", WorkspaceID: "ws", TeamID: "tm", Page: 1, Limit: 1, Order: "ASC", OrderBy: "status", ChangeType: "task", View: "compact", MemberIDs: []string{"m1", "m2"}}
	if !q.Valid() {
		t.Fatal("valid filters rejected")
	}
	input := json.RawMessage(`{"page":1,"nextPage":2,"items":[{"id":"task-1","componentType":"task","title":"hello","score":3}]}`)
	out, err := q.browsePage(input)
	var p struct {
		Digest    string
		Items     []map[string]any
		Unchanged bool
	}
	if err != nil || json.Unmarshal(out, &p) != nil || len(p.Digest) != 64 || len(p.Items) != 1 || p.Items[0]["score"] != nil {
		t.Fatal("compact page")
	}
	q.KnownDigest = p.Digest
	out, err = q.browsePage(input)
	p.Items = nil
	if err != nil || json.Unmarshal(out, &p) != nil || !p.Unchanged || p.Items != nil {
		t.Fatal("known digest")
	}
	q.Archived = true
	out, err = q.browsePage(input)
	if err != nil || json.Unmarshal(out, &p) != nil || p.Unchanged {
		t.Fatal("digest scope")
	}
	q.MemberIDs = []string{"m1", "m1"}
	if q.Valid() {
		t.Fatal("duplicate accepted")
	}
	q.MemberIDs = nil
	q.ChangeType = "project"
	if q.Valid() {
		t.Fatal("wrong route")
	}
	q.TeamID = ""
	if !q.Valid() {
		t.Fatal("workspace archived project rejected")
	}
	if _, err = q.browsePage(input); err == nil {
		t.Fatal("wrong component")
	}
}
