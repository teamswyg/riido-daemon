package main

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSelectionNeverReturnsSuppressedContext(t *testing.T) {
	data := json.RawMessage(`{"rootId":"a","works":[{"id":"a","details":{"n":9007199254740993},"body":{"content":"sensitive"},"comments":{"items":["first","second"]}},{"id":"other"}],"meetings":["meeting"]}`)
	s := readSelection{include: []string{"detail", "comments"}, comments: 1, limitComments: true}
	p, e := s.project("context", data)
	b, _ := json.Marshal(p)
	if e != nil || p["truncated"] != true || !strings.Contains(string(b), "9007199254740993") || !strings.Contains(string(b), "first") {
		t.Fatal(string(b))
	}
	for _, v := range []string{"sensitive", "second", "other", "meeting"} {
		if strings.Contains(string(b), v) {
			t.Fatal(string(b))
		}
	}
	s.known = p["digest"].(string)
	p, e = s.project("context", data)
	if e != nil || p["unchanged"] != true || p["context"] != nil {
		t.Fatal(p)
	}
	s.budget = 10
	p, e = s.project("context", data)
	if e != nil || p["unchanged"] != false || utf8.RuneCountInString(p["preview"].(string)) != 10 {
		t.Fatal(p)
	}
}
