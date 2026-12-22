package main

import (
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestCLICommentFormatAndRequestID(t *testing.T) {
	for _, tc := range []struct {
		args     []string
		accepted bool
	}{
		{[]string{"--request-id", "key", "--input-format", "html"}, true},
		{[]string{"--request-id", "key", "--input-format", "text", "--idempotency-key", "key"}, true},
		{[]string{"--request-id", "key", "--input-format", "other"}, false},
		{[]string{"--request-id", "key", "--idempotency-key", "other"}, false},
	} {
		h := newContextHarness(t, nil)
		opened := false
		h.io.userSession = func(args contextcli.Args) (*standalonecli.Service, error) {
			opened = true
			return nil, contextcli.Fail(contextcli.CodeUsage, "test", "")
		}
		_ = runComment(h.io, append([]string{"add", "--work", "abcdefgh12345678", "--team-id", "team-one", "--workspace", "ws-12345", "--body", "예시", "--dry-run"}, tc.args...))
		if opened != tc.accepted {
			t.Errorf("args %q opened=%t %s", tc.args, opened, h.stderr.String())
		}
	}
}
