package main

import (
	"strings"
	"testing"
)

// The server stores CLI comments exactly like web comments.
func TestCommentHelpDoesNotPromiseASourceLine(t *testing.T) {
	h := newContextHarness(t, nil)
	if err := runComment(h.io, []string{"--help"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.stderr.String(), "출처") {
		t.Error("help promises a source line")
	}
}
