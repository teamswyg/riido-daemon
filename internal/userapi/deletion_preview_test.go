package userapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestPermanentDeletionPreviewRequiresConsistentScopeAndVersion(t *testing.T) {
	version := strings.Repeat("a", 64)
	row := `{"id":"target","kind":"project","title":"Plan","inTrash":true}`
	raw := `{"data":{"previewCLIPermanentDeletion":{"targetId":"target","version":"` + version + `","total":2,"outsideTrash":1,"items":[` + row + `]}}}`
	for _, tc := range []struct {
		raw   string
		valid bool
	}{{raw, true}, {strings.Replace(raw, `"outsideTrash":1`, `"outsideTrash":2`, 1), false}, {strings.Replace(raw, `"inTrash":true`, `"inTrash":false`, 1), false}} {
		reader := Reader{Endpoint: "https://qa.example/graphql", Client: doerFunc(func(context.Context, *http.Request) (*http.Response, error) {
			return response(http.StatusOK, tc.raw), nil
		})}
		p, err := reader.PermanentDeletionPreview(t.Context(), "ws", "target", ActivityPagination{"1", "1"}, "")
		if tc.valid && (err != nil || p.OutsideTrash != 1) || !tc.valid && !errors.Is(err, ErrInvalidResponse) {
			t.Fatal(p, err)
		}
	}
	reader := Reader{}
	if _, e := reader.PermanentDeletionPreview(t.Context(), "ws", "target", ActivityPagination{"2", "1"}, ""); !errors.Is(e, ErrInvalidRequest) {
		t.Fatal("unversioned next page", e)
	}
}
