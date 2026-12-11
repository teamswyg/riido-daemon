package userapi

import (
	"errors"
	"testing"
)

func TestBacklogListMatchesRequestedSectionAndPage(t *testing.T) {
	const valid = `{"data":{"getCLIBacklogList":{"teamId":"team","sectionId":"section","page":1,"nextPage":2,"items":[{"id":"one","title":"정리"}]}}}`
	row, err := relationReader(valid).BacklogList(t.Context(), "team", "section", ActivityPagination{"1", "1"})
	if err != nil || row.NextPage == nil || *row.NextPage != 2 || len(row.Items) != 1 || row.Items[0].ID != "one" {
		t.Fatal(row, err)
	}
	for _, input := range []struct{ section, page string }{{"other", "1"}, {"section", "2"}} {
		if _, err := relationReader(valid).BacklogList(t.Context(), "team", input.section, ActivityPagination{input.page, "1"}); !errors.Is(err, ErrInvalidResponse) {
			t.Fatal("accepted different section or page", err)
		}
	}
}
