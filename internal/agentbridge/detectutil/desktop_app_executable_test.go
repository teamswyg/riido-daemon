package detectutil

import "testing"

func TestIsDesktopAppExecutable(t *testing.T) {
	cases := []struct {
		name, exe string
		want      bool
	}{
		{"claude", "/Users/u/Library/Application Support/Claude/claude-code/2.1.0/claude.app/Contents/MacOS/claude", true},
		{"claude", "/opt/homebrew/bin/claude", false},
		{"codex", "/Applications/ChatGPT.app/Contents/Resources/codex", true},
		{"codex", "/usr/local/bin/codex", false},
		{"cursor", "/Users/u/Library/Application Support/Claude/claude-code/x/claude", false},
		{"claude", "", false},
	}
	for _, tc := range cases {
		if got := IsDesktopAppExecutable(tc.name, tc.exe); got != tc.want {
			t.Errorf("IsDesktopAppExecutable(%q, %q) = %v, want %v", tc.name, tc.exe, got, tc.want)
		}
	}
}
