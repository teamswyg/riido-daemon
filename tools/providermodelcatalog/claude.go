package main

import (
	"context"
	"errors"
	"os"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/detectutil"
	"github.com/teamswyg/riido-daemon/internal/provider/claude"
)

func claudeModels() ([]model, error) {
	exe, ok := detectutil.ResolveExecutable(claude.DefaultExecutable, os.Getenv(claude.EnvOverride))
	if !ok {
		return nil, errors.New("claude executable unavailable")
	}
	models, err := claude.ModelCatalog(context.Background(), exe)
	if err != nil {
		return nil, err
	}
	rows := make([]model, 0, len(models))
	for _, entry := range models {
		rows = append(rows, model{ModelID: entry.ModelID, Label: entry.Label})
	}
	return rows, nil
}

func parseClaudeModels(body string) []model {
	ids := claude.ModelIDsFromHelp(body)
	rows := make([]model, 0, len(ids))
	for _, id := range ids {
		rows = append(rows, model{ModelID: id, Label: claudeModelLabel(id)})
	}
	return rows
}
