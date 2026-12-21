package userapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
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

func TestInspectBrowseFullWindow(t *testing.T) {
	q := InspectRequest{Kind: "browse", WorkspaceID: "ws", TeamID: "tm", Page: 2, Limit: 101, Order: "ASC", ChangeType: "task", View: "full"}
	r := Reader{Endpoint: "https://api.example/graphql", Client: doerFunc(func(_ context.Context, req *http.Request) (*http.Response, error) {
		var p struct {
			Query     string
			Variables struct{ Page, Limit int }
		}
		if err := json.NewDecoder(req.Body).Decode(&p); err != nil || !strings.Contains(p.Query, "full:true") || p.Variables.Limit != 100 {
			t.Fatal("invalid upstream", err)
		}
		n := p.Variables.Page
		if n < 2 || n > 3 {
			t.Fatal("unexpected transport page", n)
		}
		rows := []map[string]any{}
		for i := (n - 1) * 100; i < min(n*100, 207); i++ {
			rows = append(rows, map[string]any{"id": fmt.Sprintf("task-%d", i), "componentType": "task", "commentsCount": i})
		}
		var next any
		if n == 2 {
			next = 3
		}
		page := map[string]any{"items": rows, "page": n, "nextPage": next, "total": 207}
		raw, err := json.Marshal(map[string]any{"data": map[string]any{"result": page}})
		if err != nil {
			t.Fatal(err)
		}
		return response(200, string(raw)), nil
	})}
	for _, repeated := range []bool{false, true} {
		raw, err := r.Inspect(t.Context(), q)
		var p struct {
			Items []struct {
				ID            string
				CommentsCount int
			}
			Page, NextPage, Limit int
			Digest                string
			Unchanged             bool
		}
		if err != nil || json.Unmarshal(raw, &p) != nil || p.Page != 2 || p.NextPage != 3 || p.Limit != 101 || p.Unchanged != repeated || len(p.Digest) != 64 {
			t.Fatal("window metadata", err)
		}
		if repeated {
			if len(p.Items) > 0 {
				t.Fatal("replayed rows")
			}
			continue
		}
		if len(p.Items) != 101 || p.Items[0].ID != "task-101" || p.Items[100].CommentsCount != 201 {
			t.Fatal("wrong range")
		}
		q.KnownDigest = p.Digest
	}
}
