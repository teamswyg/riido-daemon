package detectutil

import "path/filepath"

func macOSAppResourceDirs(home string) []string {
	dirs := []string{
		"/Applications/ChatGPT.app/Contents/Resources",
		"/Applications/Codex.app/Contents/Resources",
	}
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, "Applications", "ChatGPT.app", "Contents", "Resources"),
			filepath.Join(home, "Applications", "Codex.app", "Contents", "Resources"),
		)
	}
	var nested []string
	for _, dir := range dirs {
		nested = append(nested, filepath.Join(dir, "codex-cli", "bin"), filepath.Join(dir, "codex-cli", "CodexCLI.app", "Contents", "MacOS"))
	}
	dirs = append(dirs, nested...)
	if home != "" {
		dirs = append(dirs, macOSClaudeRuntimeDirs(home, []string{"/Applications/Claude.app", filepath.Join(home, "Applications", "Claude.app")})...)
	}
	return dirs
}
