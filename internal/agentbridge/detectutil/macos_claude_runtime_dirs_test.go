package detectutil

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestMacOSClaudeRuntimeReadinessAndVersionOrder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS executable permissions fixture")
	}
	home := t.TempDir()
	app := filepath.Join(home, "Applications", "Claude.app")
	root := filepath.Join(home, "Library", "Application Support", "Claude", "claude-code")
	add := func(relative string, mode os.FileMode) string {
		t.Helper()
		file := filepath.Join(root, relative)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("#!/bin/sh\nexit 0\n"), mode); err != nil {
			t.Fatal(err)
		}
		return filepath.Dir(file)
	}
	old := add("2.1.9/claude.app/Contents/MacOS/claude", 0o755)
	newer := add("2.1.10/revision/claude.app/Contents/MacOS/claude", 0o755)
	add("2.1.99/revision/claude.app/Contents/MacOS/claude", 0o644)
	add("not-a-version/claude", 0o755)
	if got := macOSClaudeRuntimeDirs(home, []string{app}); len(got) != 0 {
		t.Fatal("cached helper must not imply an installed Claude app")
	}
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := macOSClaudeRuntimeDirs(home, []string{app}); !slices.Equal(got, []string{newer, old}) {
		t.Fatalf("ready helpers = %v, want newest executable first", got)
	}
	if got := macOSClaudeRuntimeDirs(t.TempDir(), []string{app}); len(got) != 0 {
		t.Fatal("app without a prepared helper must not be detected")
	}
}

func TestResolveDesktopAppRemainsFallbackThroughSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS symlink fixture")
	}
	home := t.TempDir()
	for _, provider := range []string{"codex", "claude"} {
		t.Run(provider, func(t *testing.T) {
			bundleDir := filepath.Join(home, "ChatGPT.app", "Contents", "Resources")
			if provider == "claude" {
				bundleDir = filepath.Join(home, "Library", "Application Support", "Claude", "claude-code", "2.1.10")
			}
			aliasDir, standaloneDir := t.TempDir(), t.TempDir()
			if err := os.MkdirAll(bundleDir, 0o755); err != nil {
				t.Fatal(err)
			}
			bundled := writeExecutable(t, filepath.Join(bundleDir, provider), "bundled")
			alias := filepath.Join(aliasDir, provider)
			if err := os.Symlink(bundled, alias); err != nil {
				t.Fatal(err)
			}
			standalone := writeExecutable(t, filepath.Join(standaloneDir, provider), "standalone")
			t.Setenv("PATH", aliasDir+string(os.PathListSeparator)+standaloneDir)
			overrideAugmentedSearchDirs(t, aliasDir, bundleDir, standaloneDir)
			if got, _ := ResolveExecutable(provider, ""); got != standalone {
				t.Fatalf("standalone executable must precede app alias: %q", got)
			}
			if got, _ := ResolveExecutable(provider, alias); got != alias {
				t.Fatalf("explicit app alias must remain pinned: %q", got)
			}
		})
	}
}
