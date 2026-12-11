package main

import (
	"testing"

	"github.com/teamswyg/riido-daemon/internal/provider/claude"
	"github.com/teamswyg/riido-daemon/internal/provider/codex"
	"github.com/teamswyg/riido-daemon/internal/provider/cursor"
	"github.com/teamswyg/riido-daemon/internal/provider/openclaw"
)

func TestGeneratedProviderModelCatalogCoversRuntimeProviders(t *testing.T) {
	for _, provider := range []string{codex.Name, cursor.Name, openclaw.Name, claude.Name} {
		models := generatedProviderRuntimeModels(provider, "")
		if len(models) <= 1 {
			t.Fatalf("generated catalog provider=%s count=%d models=%+v", provider, len(models), models)
		}
	}
}

func TestGeneratedProviderCatalogKeepsEachCallIndependent(t *testing.T) {
	initial := generatedProviderRuntimeModels(cursor.Name, "")
	if len(initial) == 0 {
		t.Fatal("empty Cursor catalog")
	}
	id := initial[0].ModelID
	selected := generatedProviderRuntimeModels(cursor.Name, " "+id+" ")
	if !selected[0].IsDefault || initial[0].IsDefault {
		t.Fatal("default leaked between lookups")
	}
	selected[0].Label = "changed"
	fresh := generatedProviderRuntimeModels(cursor.Name, "")
	if fresh[0].IsDefault || fresh[0].Label != initial[0].Label || fresh[0].Label == "changed" {
		t.Fatal("caller modified the bundled catalog")
	}
}
