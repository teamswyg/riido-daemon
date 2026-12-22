package acp

import (
	"context"
	"fmt"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func (d *driver) readySession(ctx context.Context, response map[string]any, io agentbridge.ProtocolIO) ([]agentbridge.Event, []agentbridge.Command, error) {
	models := modelsFromResponse(response)
	if d.provider == "gemini_google" {
		models = geminiModels(models)
		if d.req.Model == "" && len(models) > 0 {
			d.req.Model = models[0].ID
			if current := str(object(response["models"]), "currentModelId"); containsModel(models, current) {
				d.req.Model = current
			}
		}
		if !containsModel(models, d.req.Model) {
			return d.fail(ctx, io, "no matching Gemini model available for this account")
		}
	}
	modelCatalog.Lock()
	modelCatalog.values[d.req.Executable] = models
	modelCatalog.Unlock()
	if d.req.Model != "" {
		hasModelConfig := false
		configs, _ := response["configOptions"].([]any)
		for _, v := range configs {
			c := object(v)
			if str(c, "category") != "model" && str(c, "id") != "model" {
				continue
			}
			hasModelConfig = true
			for _, m := range configModelOptions(c) {
				if m.ID == d.req.Model {
					d.expectedID = 4
					return []agentbridge.Event{{Kind: agentbridge.EventSessionIdentified, SessionID: d.sessionID}}, nil, send(ctx, io, 4, "session/set_config_option", map[string]any{"sessionId": d.sessionID, "configId": str(c, "id"), "value": d.req.Model})
				}
			}
		}
		// A model config can list families while availableModels lists exact variants.
		if models := object(response["models"]); models != nil {
			for _, m := range modelsFromResponse(map[string]any{"models": models}) {
				if m.ID == d.req.Model {
					d.expectedID = 4
					return []agentbridge.Event{{Kind: agentbridge.EventSessionIdentified, SessionID: d.sessionID}}, nil, send(ctx, io, 4, "session/set_model", map[string]any{"sessionId": d.sessionID, "modelId": d.req.Model})
				}
			}
			return d.fail(ctx, io, "selected model is not advertised by the current ACP session")
		}
		if hasModelConfig {
			return d.fail(ctx, io, "selected model is not available in the current ACP account")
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
