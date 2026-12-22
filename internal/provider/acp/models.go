package acp

import (
	"context"
	"fmt"
	"sync"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

// Model is an account-advertised model from a native ACP session.
type Model struct{ ID, Label string }

var modelCatalog = struct {
	sync.RWMutex
	values map[string][]Model
}{values: map[string][]Model{}}

// Models returns the last catalog observed on this exact executable. No session
// is created just for discovery; startup retains the native-default sentinel.
func Models(executable string) []Model {
	modelCatalog.RLock()
	defer modelCatalog.RUnlock()
	return append([]Model(nil), modelCatalog.values[executable]...)
}

func clearModels(executable string) {
	modelCatalog.Lock()
	defer modelCatalog.Unlock()
	delete(modelCatalog.values, executable)
}

func modelsFromResponse(response map[string]any) []Model {
	var out []Model
	seen := map[string]bool{}
	add := func(id, label string) {
		if id != "" && !seen[id] && len(out) < 500 {
			if label == "" {
				label = id
			}
			out = append(out, Model{ID: id, Label: label})
			seen[id] = true
		}
	}
	if models := object(response["models"]); models != nil {
		values, _ := models["availableModels"].([]any)
		for _, v := range values {
			m := object(v)
			add(str(m, "modelId"), str(m, "name"))
		}
	}
	configs, _ := response["configOptions"].([]any)
	for _, v := range configs {
		c := object(v)
		if str(c, "category") != "model" && str(c, "id") != "model" {
			continue
		}
		for _, m := range configModelOptions(c) {
			add(m.ID, m.Label)
		}
	}
	return out
}

func configModelOptions(config map[string]any) []Model {
	var out []Model
	var walk func([]any)
	walk = func(options []any) {
		for _, v := range options {
			o := object(v)
			if nested, ok := o["options"].([]any); ok {
				walk(nested)
			} else if id := str(o, "value"); id != "" {
				out = append(out, Model{ID: id, Label: str(o, "name")})
			}
		}
	}
	opts, _ := config["options"].([]any)
	walk(opts)
	return out
}

func (d *driver) readySession(ctx context.Context, response map[string]any, io agentbridge.ProtocolIO) ([]agentbridge.Event, []agentbridge.Command, error) {
	models := modelsFromResponse(response)
	if d.provider == "gemini_google" {
		models = geminiModels(models)
		if d.req.Model == "" && len(models) > 0 {
			d.req.Model = models[0].ID
		}
		if !containsModel(models, d.req.Model) {
			return d.fail(ctx, io, "no matching Gemini model available for this account")
		}
	}
	modelCatalog.Lock()
	modelCatalog.values[d.req.Executable] = models
	modelCatalog.Unlock()
	if d.req.Model != "" {
		configs, _ := response["configOptions"].([]any)
		for _, v := range configs {
			c := object(v)
			if str(c, "category") != "model" && str(c, "id") != "model" {
				continue
			}
			for _, m := range configModelOptions(c) {
				if m.ID == d.req.Model {
					d.expectedID = 4
					return []agentbridge.Event{{Kind: agentbridge.EventSessionIdentified, SessionID: d.sessionID}}, nil, send(ctx, io, 4, "session/set_config_option", map[string]any{"sessionId": d.sessionID, "configId": str(c, "id"), "value": d.req.Model})
				}
			}
			return d.fail(ctx, io, "selected model is not available in the current ACP account")
		}
		if models := object(response["models"]); models != nil {
			for _, m := range modelsFromResponse(response) {
				if m.ID == d.req.Model {
					d.expectedID = 4
					return []agentbridge.Event{{Kind: agentbridge.EventSessionIdentified, SessionID: d.sessionID}}, nil, send(ctx, io, 4, "session/set_model", map[string]any{"sessionId": d.sessionID, "modelId": d.req.Model})
				}
			}
			return d.fail(ctx, io, "selected model is not advertised by the current ACP session")
		}
		if d.provider == "antigravity" || d.provider == "gemini_google" {
			return d.fail(ctx, io, "Antigravity did not advertise model selection for this session")
		}
	}
	err := d.sendPrompt(ctx, io)
	return []agentbridge.Event{{Kind: agentbridge.EventSessionIdentified, SessionID: d.sessionID}}, nil, err
}

func (d *driver) sendPrompt(ctx context.Context, io agentbridge.ProtocolIO) error {
	if d.sessionID == "" {
		return fmt.Errorf("ACP session is not bound")
	}
	d.expectedID = 3
	prompt := d.req.Prompt
	if d.req.SystemPrompt != "" {
		prompt = d.req.SystemPrompt + "\n\n" + prompt
	}
	return send(ctx, io, 3, "session/prompt", map[string]any{"sessionId": d.sessionID, "prompt": []any{map[string]string{"type": "text", "text": prompt}}})
}
