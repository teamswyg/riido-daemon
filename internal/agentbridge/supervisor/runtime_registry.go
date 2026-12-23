package supervisor

import (
	"context"
	"fmt"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
)

type runtimeBatchRegistrar interface {
	RegisterRuntimeBatch(context.Context, []controlplane.RuntimeRegistration) error
}

func (a *Actor) Start(ctx context.Context) error {
	runtimes := configuredRuntimes(a.cfg)
	statuses := make([]runtimeactor.Status, 0, len(runtimes))
	for _, rt := range runtimes {
		status, err := rt.Status(ctx)
		if err != nil {
			return fmt.Errorf("supervisor: runtime status: %w", err)
		}
		statuses = append(statuses, status)
	}
	if err := a.registerStartup(ctx, statuses); err != nil {
		return err
	}
	for _, status := range statuses {
		a.registeredRuntimeStates[status.RuntimeID] = runtimeRegistrationState(status)
	}
	go a.run(ctx, runtimes)
	return nil
}

// A device snapshot replaces the previous list. Never publish a partial
// provider list, or start taking work before registration is acknowledged.
func (a *Actor) registerStartup(ctx context.Context, statuses []runtimeactor.Status) error {
	if batch, ok := a.cfg.Source.(runtimeBatchRegistrar); ok {
		registrations := make([]controlplane.RuntimeRegistration, 0, len(statuses))
		for _, status := range statuses {
			registrations = append(registrations, runtimeRegistration(a.cfg.DaemonID, status))
		}
		if err := batch.RegisterRuntimeBatch(ctx, registrations); err != nil {
			return err
		}
		now := time.Now().UTC()
		for _, status := range statuses {
			a.runtimeSyncSuccess.Store(status.RuntimeID, now)
		}
		return nil
	}
	for _, status := range statuses {
		if err := a.register(ctx, status); err != nil {
			return err
		}
	}
	return nil
}

func configuredRuntimes(cfg Config) []*runtimeactor.Actor {
	if len(cfg.Runtimes) > 0 {
		out := make([]*runtimeactor.Actor, 0, len(cfg.Runtimes))
		for _, rt := range cfg.Runtimes {
			if rt != nil {
				out = append(out, rt)
			}
		}
		return out
	}
	if cfg.Runtime != nil {
		return []*runtimeactor.Actor{cfg.Runtime}
	}
	return nil
}
