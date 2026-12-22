package main

import (
	"testing"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestDocumentEditReceipt(t *testing.T) {
	a, b := "기존", "새 내용"
	q := userauth.DocumentChange{DocumentID: "doc", ExpectedRevision: "old"}
	before := userapi.DocumentBody{DocumentID: "doc", Resource: "item", Revision: "old", Content: &a}
	after := userapi.DocumentBody{DocumentID: "doc", Resource: "item", Revision: "new", Content: &b}
	for _, include := range []bool{true, false} {
		r := map[string]any{}
		editReceipt(r, q, before, after, include)
		if r["revision"] != "new" || r["content_chars"] != 4 || r["previous_content_chars"] != 2 || r["content_sha256"] == nil || r["previous_content_sha256"] == nil || r["warning"] != nil {
			t.Fatal("missing metadata")
		}
		if include && (r["content"] != b || r["previous_content"] != a) || !include && (r["content"] != nil || r["previous_content"] != nil) {
			t.Fatal("wrong disclosure")
		}
	}
	before.Revision = "other"
	r := map[string]any{}
	editReceipt(r, q, before, after, true)
	if r["previous_content"] != nil || r["warning"] == nil || r["content"] != b {
		t.Fatal("unverified previous body")
	}
	r = map[string]any{"completed": true}
	editReceipt(r, q, before, userapi.DocumentBody{}, true)
	if r["completed"] != true || r["warning"] == nil || r["revision"] != nil || r["content"] != nil {
		t.Fatal("readback failure")
	}
}
