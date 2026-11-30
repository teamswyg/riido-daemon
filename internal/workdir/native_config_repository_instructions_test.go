package workdir

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInjectPreservesRepositoryInstructions(t *testing.T) {
	for _, provider := range []string{"codex", "claude", "cursor", "openclaw", "gemini"} {
		t.Run(provider, func(t *testing.T) {
			a := NewFSAdapter(t.TempDir())
			ws, err := a.Prepare(TaskID{Workspace: "workspace", Task: "task"})
			if err != nil {
				t.Fatal(err)
			}
			file := ProviderConfigFilename(provider)
			path := filepath.Join(ws.Workdir, file)
			original := "# Repository instructions\n\nRun the full check before publishing.\n"
			if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, identity := range []string{"first agent", "updated agent"} {
				cfg := RuntimeConfig{Provider: provider, Identity: identity}
				if err := a.InjectRuntimeConfig(ws, cfg); err != nil {
					t.Fatal(err)
				}
				if got := readFile(t, path); got != original {
					t.Fatalf("repository instructions replaced: %q", got)
				}
				if got := readFile(t, filepath.Join(ws.NativeConfig, file)); got != renderRuntimeConfig(cfg) {
					t.Fatal("runtime evidence is stale")
				}
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o600 {
				t.Fatal("repository instruction mode changed")
			}
		})
	}
}

func TestInjectPreservesInstructionSymlink(t *testing.T) {
	a := NewFSAdapter(t.TempDir())
	ws, err := a.Prepare(TaskID{Workspace: "workspace", Task: "task"})
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "shared-instructions.md")
	if err := os.WriteFile(target, []byte("shared rules\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(ws.Workdir, "AGENTS.md")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := a.InjectRuntimeConfig(ws, RuntimeConfig{Provider: "codex"}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, target); got != "shared rules\n" {
		t.Fatal("injection wrote through repository symlink")
	}
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Fatal("repository symlink changed")
	}
}
