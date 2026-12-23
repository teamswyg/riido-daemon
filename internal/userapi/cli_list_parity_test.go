package userapi

import (
	"fmt"
	"strings"
	"testing"
)

func TestParityTeamListBoundaries(t *testing.T) {
	b := InspectRequest{Kind: "browse", WorkspaceID: "ws", TeamID: "tm", ChangeType: "hierarchy", Order: "ASC", Page: 1, Limit: 1}
	b.OrderBy = "projectCompletionRate"
	if !b.Valid() {
		t.Error("team project completion sort rejected")
	}
	b.Archived = true
	if b.Valid() {
		t.Error("archive cannot be reordered")
	}
	b.Archived = false
	b.ChangeType = "task"
	if b.Valid() {
		t.Error("completion sort outside hierarchy")
	}
	b.OrderBy = ""
	b.ChangeType = "hierarchy"
	b.Query = strings.Repeat("가", 171)
	if !b.Valid() {
		t.Error("513-byte query")
	}
	b.Query = ""
	for _, dst := range []*[]string{&b.ProjectIDs, &b.MemberIDs, &b.LabelIDs, &b.StatusIDs} {
		for i := 0; i < 101; i++ {
			*dst = append(*dst, fmt.Sprintf("ref-%d", i))
		}
		if !b.Valid() {
			t.Error("filter truncated or rejected")
		}
		*dst = append(*dst, "ref-0")
		if b.Valid() {
			t.Error("accepted repeated ID")
		}
		*dst = nil
	}
}
