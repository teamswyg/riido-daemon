package userapi

import (
	"context"
	"encoding/json"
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

func TestTrashKeyPreviewPreservesCanonicalID(t *testing.T) {
	version := strings.Repeat("b", 64)
	raw := `{"data":{"previewCLIPermanentDeletion":{"targetId":"opaque-id","version":"` + version + `","total":1,"outsideTrash":0,"items":[{"id":"opaque-id","kind":"task","title":"QA","inTrash":true}]}}}`
	r := Reader{Endpoint: "https://qa.example/graphql", Client: doerFunc(func(_ context.Context, req *http.Request) (*http.Response, error) {
		var body struct {
			Query     string
			Variables map[string]any
		}
		if json.NewDecoder(req.Body).Decode(&body) != nil || !strings.Contains(body.Query, "previewCLITrashWorkByKey(") || body.Variables["id"] != "QA-123" || body.Variables["ws"] != "ws" {
			t.Error("trash query scope changed")
		}
		return response(http.StatusOK, raw), nil
	})}
	p, err := r.TrashWorkKeyPreview(t.Context(), "ws", "QA-123", ActivityPagination{"1", "20"}, "")
	if err != nil || p.TargetID != "opaque-id" || p.Version != version {
		t.Fatal("unexpected preview", p, err)
	}
	raw = strings.Replace(raw, `"id":"opaque-id"`, `"id":"other"`, 1)
	if _, err = r.TrashWorkKeyPreview(t.Context(), "ws", "QA-123", ActivityPagination{"1", "20"}, ""); !errors.Is(err, ErrInvalidResponse) {
		t.Fatal("target mismatch accepted")
	}
	if _, err = r.TrashWorkKeyPreview(t.Context(), "ws", "QA-0", ActivityPagination{"1", "20"}, ""); !errors.Is(err, ErrInvalidRequest) {
		t.Fatal("invalid key accepted")
	}
}
