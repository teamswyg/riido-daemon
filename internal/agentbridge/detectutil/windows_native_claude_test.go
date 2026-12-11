package detectutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveExecutableWindowsNativeClaudeOutsidePATH(t *testing.T) {
	home := t.TempDir()
	exe := filepath.Join(home, ".local", "bin", "claude.exe")
	if err := os.MkdirAll(filepath.Dir(exe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("fixture"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	original := augmentedSearchDirs
	augmentedSearchDirs = func() []string { return windowsHomeDirs(home) }
	t.Cleanup(func() { augmentedSearchDirs = original })
	got, ok := ResolveExecutable("claude.exe", "")
	if !ok || got != exe {
		t.Fatalf("native Windows Claude = %q, found = %v; want %q", got, ok, exe)
	}
}

func TestResolveExecutableWinGetLinksOutsidePATH(t *testing.T) {
	for _, scope := range []string{"user", "machine"} {
		t.Run(scope, func(t *testing.T) {
			local := t.TempDir()
			programs := t.TempDir()
			t.Setenv("LOCALAPPDATA", local)
			t.Setenv("ProgramFiles", programs)
			t.Setenv("PATH", t.TempDir())
			dir := filepath.Join(local, "Microsoft", "WinGet", "Links")
			if scope == "machine" {
				dir = filepath.Join(programs, "WinGet", "Links")
			}
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			exe := filepath.Join(dir, "claude.exe")
			if err := os.WriteFile(exe, []byte("fixture"), 0o700); err != nil {
				t.Fatal(err)
			}
			previousHome := userHomeDir
			userHomeDir = func() (string, error) { return local, nil }
			t.Cleanup(func() { userHomeDir = previousHome })
			t.Setenv("APPDATA", local)
			overrideAugmentedSearchDirs(t, windowsWellKnownDirs()...)
			got, ok := ResolveExecutable("claude.exe", "")
			if !ok || got != exe {
				t.Fatalf("WinGet %s installation = %q; want %q", scope, got, exe)
			}
		})
	}
}
