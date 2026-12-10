package detectutil

import (
	"path/filepath"
	"strings"
)

// IsDesktopAppExecutable reports whether executable is the helper bundled by a
// desktop app (Claude.app, ChatGPT.app/Codex.app) rather than a standalone CLI.
func IsDesktopAppExecutable(name, executable string) bool {
	if executable == "" {
		return false
	}
	resolved, err := filepath.EvalSymlinks(executable)
	if err != nil {
		resolved = executable
	}
	resolved = filepath.ToSlash(resolved)
	switch name {
	case "codex":
		return strings.Contains(resolved, "/ChatGPT.app/Contents/") || strings.Contains(resolved, "/Codex.app/Contents/")
	case "claude":
		return strings.Contains(resolved, "/Library/Application Support/Claude/claude-code/")
	default:
		return false
	}
}
