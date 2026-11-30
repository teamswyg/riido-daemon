package main

import (
	"slices"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
)

func TestParseClaudeRuntimeModelHelpUsesCliAliases(t *testing.T) {
	body := []byte(`  --model <model>                       Model for the current session.
                                        Provide an alias for the latest model
                                        (e.g. 'fable', 'opus', or 'sonnet')
                                        or a model's full name
                                        (e.g. 'claude-fable-5').
  -n, --name <name>                     Set a display name`)
	models := parseClaudeRuntimeModelHelp(body)
	assertClaudeModelIDs(t, models, []string{"claude-fable-5", "fable", "haiku", "opus", "sonnet"})
	if countRuntimeModelDefaults(models) != 0 {
		t.Fatalf("default model count invalid: %+v", models)
	}
}

func TestClaudeRuntimeModelsIncludeBuiltInAliases(t *testing.T) {
	models := daemonRuntimeModels("claude")
	assertClaudeModelIDs(t, models, []string{"claude-fable-5", "fable", "haiku", "opus", "sonnet"})
	assertClaudeBaselineModels(t, models)
}

func TestParseClaudeRuntimeModelHelpKeepsAliasesOmittedFromExamples(t *testing.T) {
	models := parseClaudeRuntimeModelHelp([]byte(`  --model <model>  Model alias (e.g. 'sonnet' or 'opus').
  -n, --name <name>  Set a display name`))
	assertClaudeModelIDs(t, models, []string{"haiku", "opus", "sonnet"})
	assertClaudeBaselineModels(t, models)
}

func TestParseClaudeRuntimeModelHelpRequiresModelOption(t *testing.T) {
	if models := parseClaudeRuntimeModelHelp([]byte("Claude Code help unavailable")); len(models) != 0 {
		t.Fatalf("models = %+v", models)
	}
}

func assertClaudeModelIDs(t *testing.T, models []runtimeactor.RuntimeModel, want []string) {
	t.Helper()
	var ids []string
	for _, model := range models {
		ids = append(ids, model.ModelID)
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("model IDs = %v, want %v", ids, want)
	}
}

func assertClaudeBaselineModels(t *testing.T, models []runtimeactor.RuntimeModel) {
	t.Helper()
	want := map[string]string{"opus": "Opus", "sonnet": "Sonnet", "haiku": "Haiku"}
	for _, model := range models {
		if label, ok := want[model.ModelID]; ok {
			if model.Label != label {
				t.Errorf("model %q label = %q, want %q", model.ModelID, model.Label, label)
			}
			delete(want, model.ModelID)
		}
		if model.IsDefault {
			t.Errorf("model %q marked default without an observed provider default", model.ModelID)
		}
	}
	if len(want) != 0 {
		t.Errorf("missing baseline models: %v", want)
	}
}
