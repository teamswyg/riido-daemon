package acp

import (
	"context"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestAccountModelsAndExplicitSelection(t *testing.T) {
	d := newDriver(agentbridge.StartRequest{Cwd: "/work", Executable: "test-model-cli", Model: "allowed"})
	d.provider = "antigravity"
	w := &wireIO{}
	ctx := context.Background()
	_ = d.OnStart(ctx, w)
	_, _, _ = d.OnRaw(ctx, raw(`{"id":1,"result":{"protocolVersion":1,"agentCapabilities":{}}}`), w)
	_, _, err := d.OnRaw(ctx, raw(`{"id":2,"result":{"sessionId":"s","configOptions":[{"id":"model","category":"model","options":[{"value":"allowed","name":"Account model"}]}]}}`), w)
	if err != nil || len(w.frames) != 3 || w.frames[2]["method"] != "session/set_config_option" {
		t.Fatalf("%+v %v", w.frames, err)
	}
	if got := Models("test-model-cli"); len(got) != 1 || got[0].ID != "allowed" {
		t.Fatal(got)
	}
	_, _, err = d.OnRaw(ctx, raw(`{"id":4,"result":{}}`), w)
	if err != nil || len(w.frames) != 4 || w.frames[3]["method"] != "session/prompt" {
		t.Fatalf("%+v %v", w.frames, err)
	}
	clearModels("test-model-cli")
}

func TestUnavailableModelFailsBeforePrompt(t *testing.T) {
	d := newDriver(agentbridge.StartRequest{Model: "not-allowed"})
	d.provider = "antigravity"
	d.sessionID = "s"
	w := &wireIO{}
	e, _, err := d.readySession(context.Background(), map[string]any{"configOptions": []any{map[string]any{"id": "model", "options": []any{map[string]any{"value": "allowed"}}}}}, w)
	if err != nil || len(e) != 1 || e[0].Result.Status != agentbridge.ResultFailed || len(w.frames) != 0 {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestAntigravityBuildUsesSubcommandWithoutUnsafeFlags(t *testing.T) {
	s, err := (Adapter{Provider: "antigravity"}).BuildStart(agentbridge.StartRequest{Cwd: "/work", Model: "account-model"})
	if err != nil || s.Executable != "agy" || len(s.Args) != 2 || s.Args[0] != "acp" || s.Args[1] != "--process-per-session" {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestManagedGeminiNeverPromptsAnotherModel(t *testing.T) {
	for _, available := range []bool{false, true} {
		d := newDriver(agentbridge.StartRequest{Executable: "test-managed"})
		d.provider = "gemini_google"
		d.sessionID = "s"
		w := &wireIO{}
		options := []any{map[string]any{"value": "other", "name": "Other"}}
		if available {
			options = append(options, map[string]any{"value": "account-g", "name": "Gemini Flash"})
		}
		events, _, err := d.readySession(context.Background(), map[string]any{"configOptions": []any{map[string]any{"id": "model", "options": options}}}, w)
		if err != nil {
			t.Fatal(err)
		}
		if available {
			if len(w.frames) != 1 || w.frames[0]["method"] != "session/set_config_option" || object(w.frames[0]["params"])["value"] != "account-g" || len(Models("test-managed")) != 1 {
				t.Fatalf("wrong selection: %+v", w.frames)
			}
		} else if len(w.frames) > 0 || events[0].Result.Status != agentbridge.ResultFailed {
			t.Fatal("must fail before prompt")
		}
		clearModels("test-managed")
	}
}
