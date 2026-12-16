package main

import "testing"

func TestCommentEmojiInTerminal(t *testing.T) {
	for _, c := range []struct{ value, want string }{{"1f44d", "👍"}, {"1f469-200d-1f4bb", "👩‍💻"}, {"🎉", "🎉"}, {"1b", "1b"}, {"110000", "110000"}} {
		if got := commentEmoji(c.value); got != c.want {
			t.Errorf("%q: got %q, want %q", c.value, got, c.want)
		}
	}
}
