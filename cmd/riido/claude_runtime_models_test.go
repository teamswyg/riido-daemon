package main

import (
	"context"
	"os"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
)

func TestClaudeRuntimeModelRefreshUsesNativeApp(t *testing.T) {
	executable := os.Getenv("RIIDO_TEST_CLAUDE_APP")
	if os.Getenv("AGENTBRIDGE_INTEGRATION") != "1" || executable == "" {
		t.Skip("native app catalog requires explicit integration opt-in")
	}
	models := refreshDaemonRuntimeModels(context.Background(), runtimeactor.Capability{Provider: "claude", Executable: executable})
	assertCurrentClaudeModels(t, models)
}

func TestParseClaudeRuntimeModelHelpUsesCliAliases(t *testing.T) {
	body := []byte(`  --model <model>                       Model for the current session.
                                        Provide an alias for the latest model
                                        (e.g. 'fable', 'opus', or 'sonnet')
                                        or a model's full name
                                        (e.g. 'claude-fable-5').
  -n, --name <name>                     Set a display name`)
	models := parseClaudeRuntimeModelHelp(body)
	assertClaudeHelpModels(t, models)
	if countRuntimeModelDefaults(models) != 0 {
		t.Fatalf("default model count invalid: %+v", models)
	}
}

func TestClaudeRuntimeModelsIncludeBuiltInAliases(t *testing.T) {
	models := claudeRuntimeModels()
	want := map[string]bool{"fable": true, "opus": true, "sonnet": true, "haiku": true}
	if len(models) != len(want) {
		t.Fatalf("models = %+v", models)
	}
	for _, model := range models {
		if !want[model.ModelID] {
			t.Errorf("startup alias changed: %+v", model)
		}
	}
}

func TestEmbeddedClaudeCatalogMatchesCurrentNativeSnapshot(t *testing.T) {
	assertCurrentClaudeModels(t, generatedProviderRuntimeModels("claude", ""))
}

func assertCurrentClaudeModels(t *testing.T, models []runtimeactor.RuntimeModel) {
	t.Helper()
	want := map[string]string{"fable": "Fable 5.2", "opus": "Opus 5.5", "sonnet": "Sonnet 5.5", "haiku": "Haiku 5.5"}
	if len(models) != len(want) {
		t.Fatalf("models = %+v", models)
	}
	for _, model := range models {
		if want[model.ModelID] != model.Label {
			t.Errorf("stale model: %+v", model)
		}
	}
}

func TestParseClaudeRuntimeModelHelpRequiresModelOption(t *testing.T) {
	if models := parseClaudeRuntimeModelHelp([]byte("Claude Code help unavailable")); len(models) != 0 {
		t.Fatalf("models = %+v", models)
	}
}

func assertClaudeHelpModels(t *testing.T, models []runtimeactor.RuntimeModel) {
	t.Helper()
	want := []struct{ id, label string }{
		{"claude-fable-5", "Claude Fable 5"},
		{"fable", "Fable"},
		{"haiku", "Haiku"},
		{"opus", "Opus"},
		{"sonnet", "Sonnet"},
	}
	if len(models) != len(want) {
		t.Fatalf("models = %+v, want %+v", models, want)
	}
	for i, model := range models {
		if model.ModelID != want[i].id || model.Label != want[i].label {
			t.Errorf("model %d = %q (%q), want %q (%q)", i, model.ModelID, model.Label, want[i].id, want[i].label)
		}
	}
}

func TestClaudeStartupCatalogKeepsVersionNamesBeforeLiveProbe(t *testing.T) {
	expected := generatedProviderRuntimeModels("claude", "")
	actual := claudeRuntimeModels()
	if len(actual) != len(expected) {
		t.Fatalf("models = %+v", actual)
	}
	for i, model := range actual {
		if model.Label != expected[i].Label {
			t.Errorf("startup removed model version: %s = %q, want %q", model.ModelID, model.Label, expected[i].Label)
		}
	}
}
