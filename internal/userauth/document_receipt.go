package userauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"unicode/utf8"
)

type documentReceiptKey struct{}

// DocumentReceipt collects the extension from one verified mutation, including
// a replay. It must not turn a committed edit into a retryable failure.
type DocumentReceipt struct {
	full   bool
	fields map[string]any
}

func WithDocumentReceipt(ctx context.Context, full bool) (context.Context, *DocumentReceipt) {
	r := &DocumentReceipt{full: full}
	return context.WithValue(ctx, documentReceiptKey{}, r), r
}

func requestDocumentReceipt(ctx context.Context, input any, payload map[string]any) (*DocumentReceipt, int64) {
	const small = 16 << 10
	r, _ := ctx.Value(documentReceiptKey{}).(*DocumentReceipt)
	if r == nil {
		return nil, small
	}
	var edit bool
	switch q := input.(type) {
	case DocumentChange:
		edit = q.Description != nil
	case ProjectChange:
		edit = q.Description != nil
	case WorkChange:
		edit = q.Action == "UPDATE" && q.Description != nil
	}
	if !edit {
		return nil, small
	}
	r.fields = nil
	mode, limit := "compact", int64(small)
	if r.full {
		mode, limit = "full", 16<<20
	}
	payload["extensions"] = map[string]string{"riidoDocument": mode}
	return r, limit
}

func (r *DocumentReceipt) AddTo(out map[string]any) bool {
	if r == nil {
		return false
	}
	if r.fields == nil {
		out["warning"] = "저장 시점의 버전 정보를 확인할 수 없습니다. 문서 이력을 확인하세요."
		return false
	}
	maps.Copy(out, r.fields)
	out["revision_source"] = "commit"
	return true
}

func receiptHash(value any) bool {
	s, ok := value.(string)
	if !ok || len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (r *DocumentReceipt) capture(raw []byte, input any, id string) {
	var response struct {
		Extensions struct{ RiidoDocument map[string]any }
	}
	if json.Unmarshal(raw, &response) != nil {
		return
	}
	p := response.Extensions.RiidoDocument
	if p["success"] != true || p["format"] != "html" || p["persistence"] != "confirmed" || p["version_status"] != "native_policy" || !receiptHash(p["revision"]) {
		return
	}
	if q, ok := input.(DocumentChange); ok {
		if p["document_id"] != id || p["resource_type"] != q.Kind {
			return
		}
	} else if p["resource_id"] != id || p["resource_type"] != "component" {
		return
	}
	if _, ok := p["effects_pending"].(bool); !ok {
		return
	}
	warnings, ok := p["warnings"].([]any)
	if !ok {
		return
	}
	for _, w := range warnings {
		if _, ok := w.(string); !ok {
			return
		}
	}
	out := map[string]any{}
	for _, key := range []string{"document_id", "resource_id", "version_id", "previous_version_id"} {
		v, _ := p[key].(string)
		if !threadReadID(v) {
			return
		}
		out[key] = v
	}
	if out["version_id"] == out["previous_version_id"] {
		return
	}
	for _, key := range []string{"success", "resource_type", "revision", "format", "persistence", "version_status", "effects_pending", "warnings"} {
		out[key] = p[key]
	}
	for _, key := range []string{"content", "previous_content"} {
		n, ok := p[key+"_chars"].(float64)
		digest := p[key+"_sha256"]
		if !ok || n < 0 || n != float64(int(n)) || !receiptHash(digest) {
			return
		}
		out[key+"_chars"], out[key+"_sha256"] = int(n), digest
		if r.full {
			html, ok := p[key].(string)
			if !ok || utf8.RuneCountInString(html) != int(n) || fmt.Sprintf("%x", sha256.Sum256([]byte(html))) != digest {
				return
			}
			out[key] = html
		}
	}
	if empty, ok := p["isEmpty"].(bool); ok {
		out["isEmpty"] = empty
	}
	if r.full {
		if m, ok := p["markdown"]; ok {
			if _, valid := m.(string); valid || m == nil {
				out["markdown"] = m
			}
		}
	}
	if !r.full {
		out["content_echo"] = "omitted; pass --return-content true for full bodies"
	}
	if out["resource_type"] == "meeting" {
		// The MCP meeting-specific write also exposes this identifier by name.
		out["meeting_id"] = out["resource_id"]
	}
	r.fields = out
}
