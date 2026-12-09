package detectutil

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMacOSAppResourceDirsCoverChatGPTAndLegacyCodex(t *testing.T) {
	home := t.TempDir()
	dirs := macOSAppResourceDirs(home)
	wants := []string{
		"/Applications/ChatGPT.app/Contents/Resources",
		"/Applications/Codex.app/Contents/Resources",
		filepath.Join(home, "Applications", "ChatGPT.app", "Contents", "Resources"),
		filepath.Join(home, "Applications", "Codex.app", "Contents", "Resources"),
	}
	for _, want := range wants {
		if !containsDir(dirs, want) {
			t.Fatalf("macOS app resource dir %q missing from %v", want, dirs)
		}
	}
}

func TestResolveDesktopAppsWithoutStandaloneCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS executable layout fixture")
	}
	for _, provider := range []string{"codex", "claude"} {
		t.Run(provider, func(t *testing.T) {
			home := t.TempDir()
			var executable string
			if provider == "codex" {
				executable = filepath.Join(home, "Applications", "ChatGPT.app", "Contents", "Resources", "codex-cli", "bin", "codex")
			} else {
				if err := os.MkdirAll(filepath.Join(home, "Applications", "Claude.app"), 0o755); err != nil {
					t.Fatal(err)
				}
				executable = filepath.Join(home, "Library", "Application Support", "Claude", "claude-code", "2.1.10", "revision", "claude.app", "Contents", "MacOS", "claude")
			}
			if err := os.MkdirAll(filepath.Dir(executable), 0o755); err != nil {
				t.Fatal(err)
			}
			writeExecutable(t, executable, "app runtime")
			var dirs []string
			for _, dir := range macOSAppResourceDirs(home) {
				if strings.HasPrefix(dir, home+string(os.PathSeparator)) {
					dirs = append(dirs, dir)
				}
			}
			t.Setenv("PATH", t.TempDir())
			overrideAugmentedSearchDirs(t, dirs...)
			got, ok := ResolveExecutable(provider, "")
			if !ok || got != executable {
				t.Fatalf("app-only %s = %q ok=%v, want %q", provider, got, ok, executable)
			}
		})
	}
}

func TestResolveExecutableFindsChatGPTBundledCodex(t *testing.T) {
	resourceDir := filepath.Join(t.TempDir(), "ChatGPT.app", "Contents", "Resources")
	if err := os.MkdirAll(resourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	want := writeExecutable(t, filepath.Join(resourceDir, "codex"), "codex-cli test")
	t.Setenv("PATH", t.TempDir())
	overrideAugmentedSearchDirs(t, resourceDir)
	got, ok := ResolveExecutable("codex", "")
	if !ok || got != want {
		t.Fatalf("bundled codex = %q ok=%v, want %q", got, ok, want)
	}
}
