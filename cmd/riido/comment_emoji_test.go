package main

import (
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestCommentIDWithTeamAndWorkspace(t *testing.T) {
	for _, tc := range []struct {
		workspace string
		valid     bool
	}{{"ws-12345", true}, {"", false}, {"bad workspace", false}} {
		h := newContextHarness(t, nil)
		opened := false
		h.io.userSession = func(args contextcli.Args) (*standalonecli.Service, error) {
			opened = true
			if args.Workspace != tc.workspace {
				t.Fatal(args.Workspace)
			}
			return nil, contextcli.Fail(contextcli.CodeUsage, "test", "")
		}
		_ = runComment(h.io, []string{"add", "--work", "abcdefgh12345678", "--team-id", "team-one", "--workspace", tc.workspace, "--body", "예시", "--idempotency-key", "check-comment-123", "--dry-run"})
		if opened != tc.valid {
			t.Errorf("workspace %q opened %t: %s", tc.workspace, opened, h.stderr.String())
		}
	}
}

func TestCommentEmojiInTerminal(t *testing.T) {
	for _, c := range []struct{ value, want string }{{"1f44d", "👍"}, {"1f469-200d-1f4bb", "👩‍💻"}, {"🎉", "🎉"}, {"1b", "1b"}, {"110000", "110000"}} {
		if got := commentEmoji(c.value); got != c.want {
			t.Errorf("%q: got %q, want %q", c.value, got, c.want)
		}
	}
}
