package userapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func pageReader(t *testing.T, operation, items string, total int, calls *[]int, mismatch bool) Reader {
	t.Helper()
	return Reader{Endpoint: "https://api.example/graphql", Client: doerFunc(func(_ context.Context, r *http.Request) (*http.Response, error) {
		var req struct {
			Query     string
			Variables map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(req.Query, "getComponent(") {
			return response(200, `{"data":{"getComponent":{"id":"work-one"}}}`), nil
		}
		vars := req.Variables
		if q, ok := vars["options"].(map[string]any); ok {
			vars = q
		}
		if q, ok := vars["pagination"].(map[string]any); ok {
			vars = q
		}
		page, _ := strconv.Atoi(fmt.Sprint(vars["page"]))
		limit, _ := strconv.Atoi(fmt.Sprint(vars["limit"]))
		if limit < 1 || limit > 100 || page < 1 || !strings.Contains(req.Query, operation+"(") {
			t.Fatalf("invalid native request %s %#v", req.Query, vars)
		}
		if operation == "getIntakes" && (vars["createdAtStart"] != "2026-12-20T11:00:00+09:00" || vars["closed"] != "true") {
			t.Fatal("intake filter lost")
		}
		if operation == "getBacklogSections" && vars["query"] != "needle" {
			t.Fatal("section filter lost")
		}
		*calls = append(*calls, page)
		if mismatch && len(*calls) > 1 {
			total++
		}
		start, end := (page-1)*limit, min(page*limit, total)
		rows := []map[string]any{}
		for i := start; i < end; i++ {
			rows = append(rows, map[string]any{"id": fmt.Sprintf("item-%d", i), "status": "open", "replyCount": 1, "createdAt": "now", "updatedAt": "now", "startDate": "2026-12-01T00:00:00Z", "endDate": "2026-12-02T00:00:00Z", "backlogsCount": 37})
		}
		var prev, next any
		if page > 1 {
			prev = page - 1
		}
		if end < total {
			next = page + 1
		}
		meta := map[string]any{"total": total, "currentPage": page, "lastPage": (total + limit - 1) / limit, "nextPage": next, "prevPage": prev}
		data := map[string]any{items: rows, "meta": meta, "teamId": "team-one", "sectionId": "section-one", "page": page, "nextPage": next}
		raw, err := json.Marshal(map[string]any{"data": map[string]any{operation: data}})
		if err != nil {
			t.Fatal(err)
		}
		return response(200, string(raw)), nil
	})}
}

func TestWideOffsetPages(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, key string
		read      func(Reader, ActivityPagination) (any, error)
	}{
		{"getSprints", "sprints", func(r Reader, p ActivityPagination) (any, error) { return r.SprintList(ctx, "team-one", p) }},
		{"getIntakes", "intakes", func(r Reader, p ActivityPagination) (any, error) {
			return r.IntakeList(ctx, "team-one", p, true, IntakeFilters{Start: "2026-12-20T11:00:00+09:00"})
		}},
		{"getComponentComments", "comments", func(r Reader, p ActivityPagination) (any, error) {
			return r.Comments(ctx, "work-one", "team-one", CommentPagination(p))
		}},
		{"getBacklogSections", "sections", func(r Reader, p ActivityPagination) (any, error) {
			n, _ := strconv.Atoi(p.Page)
			return r.SectionPage(ctx, "team-one", SectionFilter{Page: n, Limit: 101, Query: "needle"})
		}},
		{"getCLIBacklogList", "items", func(r Reader, p ActivityPagination) (any, error) {
			return r.BacklogList(ctx, "team-one", "section-one", p)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, v := range []struct {
				page, total, count int
				prev, next         string
				native             []int
			}{
				{1, 0, 0, "null", "null", []int{1}},
				{2, 205, 101, "1", "3", []int{2, 3}},
				{3, 205, 3, "2", "null", []int{3}},
				{4, 205, 0, "3", "null", []int{4}},
			} {
				var calls []int
				r := pageReader(t, tc.name, tc.key, v.total, &calls, false)
				res, err := tc.read(r, ActivityPagination{Page: strconv.Itoa(v.page), Limit: "101"})
				if err != nil {
					t.Fatalf("page=%d err=%v", v.page, err)
				}
				raw, err := json.Marshal(res)
				if err != nil {
					t.Fatal(err)
				}
				var data map[string]json.RawMessage
				var meta OffsetMeta
				var rows []struct {
					ID            string
					BacklogsCount int
				}
				if json.Unmarshal(raw, &data) != nil || json.Unmarshal(data[tc.key], &rows) != nil || rows == nil || json.Unmarshal(data["meta"], &meta) != nil || !validCommentMeta(&meta, CommentPagination{Page: strconv.Itoa(v.page), Limit: "101"}) || int(*meta.Total) != v.total || string(meta.NextPage) != v.next || string(meta.PrevPage) != v.prev || len(rows) != v.count || !slices.Equal(calls, v.native) {
					t.Fatalf("page=%d calls=%v count=%d meta=%s", v.page, calls, len(rows), data["meta"])
				}
				for i, row := range rows {
					if row.ID != fmt.Sprintf("item-%d", (v.page-1)*101+i) || tc.key == "sections" && row.BacklogsCount != 37 {
						t.Fatalf("misaligned item %d %+v", i, row)
					}
				}
				if tc.key == "items" && (string(data["nextPage"]) != v.next || string(data["page"]) != strconv.Itoa(v.page)) {
					t.Fatalf("backlog page=%s next=%s", data["page"], data["nextPage"])
				}
			}
			var calls []int
			r := pageReader(t, tc.name, tc.key, 205, &calls, true)
			if _, err := tc.read(r, ActivityPagination{Page: "2", Limit: "101"}); !errors.Is(err, ErrInvalidResponse) {
				t.Fatalf("changed total err=%v", err)
			}
		})
	}
}

func TestReplyWorkspaceAuthor(t *testing.T) {
	if !strings.Contains(repliesQuery, "workspaceAuthor{id nickname status}") {
		t.Fatal("replies do not select workspace author")
	}
	r := commentReader(t, `{"data":{"getCommentReplies":[{"id":"reply","createdAt":"now","updatedAt":"now","status":"active","workspaceAuthor":{"id":"member-one","nickname":"Uma","status":"active"}}]}}`)
	replies, err := r.Replies(context.Background(), "work-one", "team-one", "comment-one")
	if err != nil || len(replies) != 1 || replies[0].WorkspaceAuthor == nil || replies[0].WorkspaceAuthor.Nickname != "Uma" {
		t.Fatalf("replies=%v err=%v", replies, err)
	}
}
