package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
)

func main() {
	out := flag.String("out", "cmd/riido/provider_model_catalog.generated.json", "output path")
	provider := flag.String("provider", "", "refresh one provider in the existing catalog")
	flag.Parse()
	var catalog catalog
	var err error
	if *provider == "" {
		catalog, err = buildCatalog()
	} else {
		catalog, err = refreshProviderCatalog(*out, *provider)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	body, err := json.MarshalIndent(catalog, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, append(body, '\n'), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func refreshProviderCatalog(path, provider string) (catalog, error) {
	builders := map[string]func() ([]model, error){
		"claude": claudeModels, "cursor": cursorModels, "codex": codexModels, "openclaw": openClawModels,
	}
	build, ok := builders[provider]
	if !ok {
		return catalog{}, fmt.Errorf("unknown provider %q", provider)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return catalog{}, err
	}
	var result catalog
	if err := json.Unmarshal(body, &result); err != nil {
		return catalog{}, err
	}
	if err := validateCatalog(result); err != nil {
		return catalog{}, err
	}
	rows, err := build()
	if err != nil {
		return catalog{}, err
	}
	result.Providers[provider] = rows
	return result, validateCatalog(result)
}

func buildCatalog() (catalog, error) {
	providers := make(map[string][]model)
	var err error
	if providers["cursor"], err = cursorModels(); err != nil {
		return catalog{}, fmt.Errorf("cursor model catalog: %w", err)
	}
	if providers["claude"], err = claudeModels(); err != nil {
		return catalog{}, fmt.Errorf("claude model catalog: %w", err)
	}
	if providers["codex"], err = codexModels(); err != nil {
		return catalog{}, fmt.Errorf("codex model catalog: %w", err)
	}
	if providers["openclaw"], err = openClawModels(); err != nil {
		return catalog{}, fmt.Errorf("openclaw model catalog: %w", err)
	}
	result := catalog{
		SchemaVersion: "riido-provider-model-catalog.v1",
		Providers:     providers,
	}
	if err := validateCatalog(result); err != nil {
		return catalog{}, err
	}
	return result, nil
}
