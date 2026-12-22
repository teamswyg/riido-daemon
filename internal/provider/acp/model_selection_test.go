package acp

import (
	"context"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestGeminiAdvertisedVariantAndFamily(t *testing.T) {
	for _, tc := range []struct{ model, method, key, want string }{
		{"", "session/set_model", "modelId", "gemini-helium-high"},
		{"gemini-helium-low", "session/set_model", "modelId", "gemini-helium-low"},
		{"gemini-helium", "session/set_config_option", "value", "gemini-helium"},
		{"gemini-fake", "", "", ""},
		{"other", "", "", ""},
	} {
		d := newDriver(agentbridge.StartRequest{Executable: "mixed-gemini", Model: tc.model})
		d.provider = "gemini_google"
		w := &wireIO{}
		ctx := context.Background()
		_ = d.OnStart(ctx, w)
		_, _, _ = d.OnRaw(ctx, raw(`{"id":1,"result":{"protocolVersion":1,"agentCapabilities":{}}}`), w)
		events, _, err := d.OnRaw(ctx, raw(`{"id":2,"result":{"sessionId":"s","models":{"currentModelId":"gemini-helium-high","availableModels":[{"modelId":"other"},{"modelId":"gemini-helium-low"},{"modelId":"gemini-helium-high"}]},"configOptions":[{"id":"model","category":"model","options":[{"value":"gemini-helium"}]}]}}`), w)
		if err != nil {
			t.Fatal(err)
		}
		if tc.method == "" {
			if len(w.frames) != 2 || len(events) == 0 || events[0].Result.Status != agentbridge.ResultFailed {
				t.Fatalf("unavailable %q not rejected", tc.model)
			}
			continue
		}
		if len(w.frames) != 3 || w.frames[2]["method"] != tc.method || object(w.frames[2]["params"])[tc.key] != tc.want {
			t.Fatalf("selection for %q: %v", tc.model, w.frames)
		}
		_, _, err = d.OnRaw(ctx, raw(`{"id":4,"result":{}}`), w)
		if err != nil || len(w.frames) != 4 || w.frames[3]["method"] != "session/prompt" {
			t.Fatalf("no prompt for %q: %v", tc.model, err)
		}
	}
	clearModels("mixed-gemini")
}
