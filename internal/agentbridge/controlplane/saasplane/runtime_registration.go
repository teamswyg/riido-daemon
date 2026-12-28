package saasplane

import (
	"context"
	"errors"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
)

func (p *Plane) RegisterRuntime(ctx context.Context, rt controlplane.RuntimeRegistration) error {
	return p.registerRuntimes(ctx, []controlplane.RuntimeRegistration{rt}, false)
}

func (p *Plane) RegisterRuntimeBatch(ctx context.Context, registrations []controlplane.RuntimeRegistration) error {
	return p.registerRuntimes(ctx, registrations, true)
}

func (p *Plane) registerRuntimes(ctx context.Context, registrations []controlplane.RuntimeRegistration, startup bool) error {
	if !p.dynamicBindingsEnabled() {
		return nil
	}
	var runtimes []RuntimeSnapshotRecord
	var deviceName string
	var version uint64
	err := p.withState(ctx, func(s *planeState) {
		changed := false
		for _, rt := range registrations {
			snapshot, name, ok := runtimeSnapshotFromRegistration(rt)
			if !ok {
				continue
			}
			s.registeredRuntimes[snapshot.RuntimeID] = snapshot
			if name != "" {
				s.registeredDeviceName = name
			}
			changed = true
		}
		if changed {
			s.registrationPending = true
			s.registrationVersion++
			version = s.registrationVersion
			deviceName = s.registeredDeviceName
			runtimes = sortedRuntimeSnapshots(s.registeredRuntimes)
		}
	})
	if err != nil || len(runtimes) == 0 {
		return err
	}
	err = p.postRuntimeSnapshot(ctx, runtimes, deviceName)
	// The transport shares one deadline across its normal attempts. On startup
	// let a single slow request recover without restarting all provider actors.
	if startup && errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		if waitErr := waitJSONRetry(ctx, 1); waitErr != nil {
			return waitErr
		}
		err = p.postRuntimeSnapshot(ctx, runtimes, deviceName)
	}
	if err == nil {
		p.confirmRegistration(ctx, version)
	}
	return err
}

func (p *Plane) DeregisterRuntime(context.Context, string) error {
	return nil
}
