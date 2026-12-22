package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestContextParityBudget(t *testing.T) {
	raw := map[string]any{"rootId": "a", "works": []any{map[string]any{"id": "a", "details": map[string]any{"title": "ok"}, "body": map[string]any{"content": strings.Repeat("한", 2000)}, "comments": map[string]any{"items": []any{1, 2}, "complete": true}}}}
	s := readSelection{budget: 1000, comments: 1, limitComments: true, include: []string{"detail", "body", "comments"}}
	out, e := s.project("context", raw)
	b, _ := json.Marshal(out)
	if e != nil || out["complete"] != false || out["comments_complete"] != false || out["sections"] == nil || out["omitted"] == nil || !strings.Contains(string(b), "budget") || strings.Contains(string(b), strings.Repeat("한", 100)) {
		t.Fatal(e, string(b))
	}
	s.known = out["digest"].(string)
	out, e = s.project("context", raw)
	if e != nil || out["unchanged"] != true || out["context"] != nil {
		t.Fatal(e, out)
	}
}
