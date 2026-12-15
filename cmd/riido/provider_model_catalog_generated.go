package main

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
)

//go:embed provider_model_catalog.generated.json
var providerModelCatalogJSON []byte

type generatedProviderModelCatalog struct {
	Providers map[string][]generatedProviderModel `json:"providers"`
}

type generatedProviderModel struct {
	ModelID string `json:"model_id"`
	Label   string `json:"label"`
}

var bundledRuntimeModels = sync.OnceValue(func() map[string][]runtimeactor.RuntimeModel {
	var catalog generatedProviderModelCatalog
	if err := json.Unmarshal(providerModelCatalogJSON, &catalog); err != nil {
		return nil
	}
	result := make(map[string][]runtimeactor.RuntimeModel, len(catalog.Providers))
	for provider, candidates := range catalog.Providers {
		models := make([]runtimeactor.RuntimeModel, 0, len(candidates))
		for _, candidate := range candidates {
			models = append(models, runtimeactor.RuntimeModel{ModelID: candidate.ModelID, Label: candidate.Label})
		}
		result[provider] = normalizeRuntimeModels(models, "")
	}
	return result
})

func generatedProviderRuntimeModels(provider, defaultID string) []runtimeactor.RuntimeModel {
	models := slices.Clone(bundledRuntimeModels()[provider])
	return markRuntimeModelDefault(models, strings.TrimSpace(defaultID))
}
