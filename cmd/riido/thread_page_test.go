package main

import (
	"testing"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func TestPageBindsScopeAndPrefix(t *testing.T) {
	makeList := func(id string) *userapi.ThreadList {
		return &userapi.ThreadList{RetainedHistory: userapi.RetainedHistory{TaskID: id}, Threads: []userapi.ThreadSummary{{MessageCount: 1}, {MessageCount: 2}}}
	}
	p := makeList("a")
	next, ok := pageHistory(p, 0, 1, "")
	if !ok || next == "" || len(p.Threads) != 1 || p.ProjectionComplete {
		t.Fatal(p)
	}
	two := makeList("a")
	if tail, ok := pageHistory(two, 1, 1, next); !ok || tail != "" || two.Threads[0].MessageCount != 2 {
		t.Fatal(two)
	}
	changed := makeList("a")
	changed.Threads[0].MessageCount++
	for _, q := range []*userapi.ThreadList{changed, makeList("b")} {
		if _, ok := pageHistory(q, 1, 1, next); ok {
			t.Fatal("cursor accepted")
		}
	}
}
