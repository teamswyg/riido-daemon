package main

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/provider/acp"
)

// Desktop executable overrides enter through the same boundary as existing providers.
type bridgeACPAdapter struct{ acp.Adapter }

func (a bridgeACPAdapter) Detect(ctx context.Context, env agentbridge.DetectEnv) (agentbridge.DetectResult, error) {
	return a.Adapter.Detect(ctx, providerDetectEnvironment(env))
}
