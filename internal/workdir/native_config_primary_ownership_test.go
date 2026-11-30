package workdir

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInjectRefreshesOnlyUneditedManagedInstructions(t *testing.T) {
	a, ws := preparedTestWorkspace(t, "managed")
	cfg := RuntimeConfig{Provider: "codex", Identity: "first"}
	if err := a.InjectRuntimeConfig(ws, cfg); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(ws.Workdir, "AGENTS.md")
	manifestPath := filepath.Join(ws.NativeConfig, NativeConfigManifestPath)
	first := readNativeConfigManifest(t, manifestPath).ManagedPrimarySHA256
	if first == "" {
		t.Fatal("new primary lacks ownership evidence")
	}
	cfg.Identity = "second"
	if err := a.InjectRuntimeConfig(ws, cfg); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != cfg.Instructions() {
		t.Fatal("managed primary was not refreshed")
	}
	second := readNativeConfigManifest(t, manifestPath).ManagedPrimarySHA256
	if second == "" || first == second {
		t.Fatal("ownership evidence did not refresh")
	}
	if err := os.WriteFile(path, []byte("repository edits\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.InjectRuntimeConfig(ws, cfg); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != "repository edits\n" {
		t.Fatal("edited primary was replaced")
	}
	if readNativeConfigManifest(t, manifestPath).ManagedPrimarySHA256 != "" {
		t.Fatal("edited primary retained generated ownership")
	}
}

func TestInjectPreservesRetainedInstructionsWithoutOwnership(t *testing.T) {
	a, ws := preparedTestWorkspace(t, "original")
	if err := a.InjectRuntimeConfig(ws, RuntimeConfig{Provider: "codex", Identity: "old"}); err != nil {
		t.Fatal(err)
	}
	original := readFile(t, filepath.Join(ws.Workdir, "AGENTS.md"))
	// Native session resume keeps Workdir, but uses a new run's evidence tree.
	ws.NativeConfig = t.TempDir()
	if err := a.InjectRuntimeConfig(ws, RuntimeConfig{Provider: "codex", Identity: "current"}); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(ws.Workdir, "AGENTS.md")) != original {
		t.Fatal("ownership inferred from runtime-looking content")
	}
	if readNativeConfigManifest(t, filepath.Join(ws.NativeConfig, NativeConfigManifestPath)).ManagedPrimarySHA256 != "" {
		t.Fatal("retained file claimed without ownership")
	}
}

func TestInjectPreservesDanglingInstructionSymlink(t *testing.T) {
	a, ws := preparedTestWorkspace(t, "dangling")
	target := filepath.Join(t.TempDir(), "missing.md")
	if err := os.Symlink(target, filepath.Join(ws.Workdir, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	if err := a.InjectRuntimeConfig(ws, RuntimeConfig{Provider: "codex"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("created dangling symlink target")
	}
}
