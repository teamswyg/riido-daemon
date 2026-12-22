package userapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestInspectBrowseArchivedHierarchy(t *testing.T) {
	for _, team := range []string{"tm", ""} {
		q := InspectRequest{Kind: "browse", WorkspaceID: "ws", TeamID: team, ChangeType: "hierarchy", Archived: true, Order: "DESC", Query: "release", MemberIDs: []string{"wm"}, ProjectIDs: []string{"p"}, Page: 2, Limit: 2}
		r := Reader{Endpoint: "https://api.example/graphql", Client: doerFunc(func(_ context.Context, req *http.Request) (*http.Response, error) {
			var in struct {
				Variables struct {
					Ws, Tm, Kind, Query string
					Archived            bool
					Members, Projects   []string
					Page, Limit         int
				}
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				t.Fatal(err)
			}
			v := in.Variables
			if v.Ws != "ws" || v.Tm != team || v.Kind != "hierarchy" || !v.Archived || v.Query != "release" || v.Page != 2 || v.Limit != 2 || len(v.Members) != 1 || v.Members[0] != "wm" || len(v.Projects) != 1 || v.Projects[0] != "p" {
				t.Fatalf("archive scope lost: %+v", v)
			}
			rows := `[{"id":"p","componentType":"project","isArchived":true},{"id":"m","componentType":"milestone","isArchived":true,"archivedDate":"2026-12-22T00:00:00.000Z"}]`
			if team != "" {
				rows = `[{"id":"m","componentType":"milestone","isArchived":false},{"id":"t","componentType":"task","isArchived":true,"archivedDate":"2026-12-22T00:00:00.000Z","workspaceMembers":[{"id":"wm"}]}]`
			}
			return response(200, `{"data":{"result":{"page":2,"limit":2,"total":6,"nextPage":3,"meta":{"currentPage":2,"lastPage":3},"items":`+rows+`}}}`), nil
		})}
		raw, err := r.Inspect(t.Context(), q)
		var page struct {
			Items []struct {
				ID, ArchivedDate string
				IsArchived       bool
				WorkspaceMembers []struct{ ID string }
			}
			Meta            struct{ LastPage int }
			Total, NextPage int
		}
		if err != nil || json.Unmarshal(raw, &page) != nil || len(page.Items) != 2 || page.Items[1].ArchivedDate == "" || page.Meta.LastPage != 3 || page.NextPage != 3 || page.Total != 6 {
			t.Errorf("team %q: %s %v", team, raw, err)
			continue
		}
		a, b := page.Items[0], page.Items[1]
		if team == "" && (a.ID != "p" || b.ID != "m") || team != "" && (a.ID != "m" || a.IsArchived || b.ID != "t" || len(b.WorkspaceMembers) != 1 || b.WorkspaceMembers[0].ID != "wm") {
			t.Errorf("unexpected archive: %s", raw)
		}
	}
}

func TestInspectBrowseArchivedCompact(t *testing.T) {
	q := InspectRequest{Kind: "browse", WorkspaceID: "ws", TeamID: "tm", ChangeType: "task", Archived: true, Order: "DESC", Page: 1, Limit: 1, View: "compact"}
	raw, err := q.browsePage(json.RawMessage(`{"page":1,"items":[{"id":"t","componentType":"task","isArchived":true,"archivedDate":"2026-12-22T00:00:00.000Z","score":3}]}`))
	var p struct{ Items []map[string]any }
	if err != nil || json.Unmarshal(raw, &p) != nil || len(p.Items) != 1 || p.Items[0]["archivedDate"] == nil || p.Items[0]["isArchived"] != true || p.Items[0]["score"] != nil {
		t.Fatalf("%s %v", raw, err)
	}
}

func TestInspectBrowseArchivedHierarchyRejectsIgnoredFilters(t *testing.T) {
	base := InspectRequest{Kind: "browse", WorkspaceID: "ws", TeamID: "tm", ChangeType: "hierarchy", Archived: true, Order: "DESC", Page: 1, Limit: 2}
	for _, mutate := range []func(*InspectRequest){
		func(q *InspectRequest) { q.LabelIDs = []string{"l"} },
		func(q *InspectRequest) { q.StatusIDs = []string{"s"} },
		func(q *InspectRequest) { q.OrderBy = "status" },
		func(q *InspectRequest) { q.Order = "ASC" },
		func(q *InspectRequest) { q.TeamID = "bad/id" },
		func(q *InspectRequest) { q.TeamID = ""; q.Archived = false },
		func(q *InspectRequest) { q.IncludeArchived = true },
	} {
		q := base
		mutate(&q)
		if q.Valid() {
			t.Errorf("accepted %+v", q)
		}
	}
}

func TestInspectBrowseArchivedLargeEmptyPage(t *testing.T) {
	reader := Reader{Endpoint: "https://api.example/graphql", Client: doerFunc(func(_ context.Context, _ *http.Request) (*http.Response, error) {
		return response(200, `{"data":{"result":{"page":1,"limit":100,"total":0,"nextPage":null,"items":[]}}}`), nil
	})}
	for team, last := range map[string]int{"tm": 0, "": 1} {
		q := InspectRequest{Kind: "browse", WorkspaceID: "ws", TeamID: team, ChangeType: "hierarchy", Archived: true, Page: 1, Limit: 101, Order: "DESC"}
		raw, err := reader.Inspect(t.Context(), q)
		var page struct {
			Items []any
			Meta  struct{ LastPage *int }
		}
		if err != nil || json.Unmarshal(raw, &page) != nil || page.Items == nil || page.Meta.LastPage == nil || *page.Meta.LastPage != last {
			t.Fatalf("team %q: %s %v", team, raw, err)
		}
	}
}

func TestInspectBrowseArchivedWorkspaceRejectsWrongRows(t *testing.T) {
	q := InspectRequest{Kind: "browse", WorkspaceID: "ws", ChangeType: "hierarchy", Archived: true, Order: "DESC", Page: 1, Limit: 2}
	for _, row := range []string{
		`{"id":"t","componentType":"task","isArchived":true}`,
		`{"id":"p","componentType":"project","isArchived":false}`,
	} {
		if _, err := q.browsePage(json.RawMessage(`{"page":1,"items":[` + row + `]}`)); err == nil {
			t.Errorf("accepted workspace row %s", row)
		}
	}
}
