package main

import (
	"context"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func TestParityMilestoneHelp(t *testing.T) {
	if !strings.Contains(projectEditUsage("milestone"), "--project-id") || strings.Contains(projectEditUsage("project"), "--project-id") {
		t.Fatal("missing or wrong parent flag")
	}
}

func TestParitySearchCursorAndFlags(t *testing.T) {
	for _, cycle := range []bool{false, true} {
		n := 0
		page, err := followWorkSearch(context.Background(), func(_ context.Context, q userapi.WorkSearchRequest) (*userapi.WorkSearchPage, error) {
			n++
			f := n < 3 || cycle
			final := !f
			if n > 3 {
				t.Fatal("followed cycle")
			}
			var next *string
			if f {
				x := []string{"A", "B", "A"}[n-1]
				next = &x
			}
			return &userapi.WorkSearchPage{Complete: final, Limit: 2, NextCursor: next, HasMoreMatches: &f, RankingComplete: &final}, nil
		}, userapi.WorkSearchRequest{Limit: 2}, false)
		if cycle {
			if err == nil {
				t.Error("cursor cycle not rejected")
			}
			continue
		}
		if err != nil || !page.Complete || *page.HasMoreMatches || !*page.RankingComplete {
			t.Errorf("stale search metadata %+v", page)
		}
	}
}

func TestParityCommentMeta(t *testing.T) {
	page := map[string]any{"total": 7, "page": 2, "limit": 3, "nextPage": 3}
	addContextCommentMeta(page)
	m := page["meta"].(map[string]any)
	if m["total"] != 7 || m["currentPage"] != 2 || m["nextPage"] != 3 || m["prevPage"] != 1 || m["lastPage"] != 3 {
		t.Fatal(m)
	}
	denied := map[string]any{"page": 1, "status": "denied"}
	addContextCommentMeta(denied)
	if denied["meta"] != nil {
		t.Fatal(denied)
	}
}
