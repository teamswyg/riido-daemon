package acp

import "sync"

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
