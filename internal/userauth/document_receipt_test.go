package userauth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDocumentReceipt(t *testing.T) {
	text := "<p>오늘 ✅</p>"
	input := DocumentChange{Kind: "meeting", DocumentID: "doc", Description: &text}
	p := map[string]any{"success": true, "format": "html", "persistence": "confirmed", "version_status": "native_policy", "version_id": "new", "previous_version_id": "old", "revision": strings.Repeat("a", 64), "effects_pending": false, "warnings": []string{}, "resource_type": "meeting", "resource_id": "item", "document_id": "doc", "untrusted": "hidden"}
	for k, v := range map[string]string{"content": text, "previous_content": ""} {
		p[k] = v
		p[k+"_chars"] = utf8.RuneCountInString(v)
		p[k+"_sha256"] = fmt.Sprintf("%x", sha256.Sum256([]byte(v)))
	}
	encode := func() []byte {
		raw, err := json.Marshal(map[string]any{"extensions": map[string]any{"riidoDocument": p}})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	for _, full := range []bool{true, false} {
		ctx, r := WithDocumentReceipt(context.Background(), full)
		payload := map[string]any{}
		got, limit := requestDocumentReceipt(ctx, input, payload)
		if got != r || payload["extensions"] == nil || (limit > 16<<10) != full {
			t.Fatal("request mode")
		}
		r.capture(encode(), input, "doc")
		out := map[string]any{}
		if !r.AddTo(out) || out["meeting_id"] != "item" || out["revision_source"] != "commit" || out["untrusted"] != nil || out["version_id"] != "new" || out["previous_content_chars"] != 0 || out["content_chars"] != 11 {
			t.Fatalf("receipt fields %v", out)
		}
		if full && (out["content"] != text || out["previous_content"] != "") || !full && (out["content"] != nil || out["previous_content"] != nil) {
			t.Fatal("disclosure")
		}
	}
	for k, bad := range map[string]any{"document_id": "other", "content": "changed", "previous_content_chars": 7, "version_id": "old", "warnings": true, "revision": "short", "effects_pending": nil} {
		old := p[k]
		p[k] = bad
		r := DocumentReceipt{full: true}
		r.capture(encode(), input, "doc")
		out := map[string]any{"completed": true}
		if r.AddTo(out) || out["warning"] == nil || out["completed"] != true || out["content"] != nil {
			t.Errorf("accepted %s", k)
		}
		p[k] = old
	}
	p["resource_type"] = "component"
	for _, q := range []any{WorkChange{Action: "UPDATE", WorkFields: WorkFields{Description: &text}}, ProjectChange{Description: &text}} {
		ctx, r := WithDocumentReceipt(context.Background(), false)
		if got, _ := requestDocumentReceipt(ctx, q, map[string]any{}); got != r {
			t.Fatal("missing request")
		}
		r.capture(encode(), q, "item")
		out := map[string]any{}
		if !r.AddTo(out) || out["meeting_id"] != nil {
			t.Fatal("missing component receipt")
		}
	}
}
