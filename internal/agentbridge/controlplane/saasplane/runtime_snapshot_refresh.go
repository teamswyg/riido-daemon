package saasplane

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
)

func (p *Plane) refreshRegisteredRuntimeSnapshot(ctx context.Context, hb controlplane.RuntimeHeartbeat) error {
	now := time.Now()
	var runtimes []RuntimeSnapshotRecord
	var name string
	var version uint64
	var compact bool
	err := p.withState(ctx, func(s *planeState) {
		if len(s.registeredRuntimes) == 0 {
			fallback, ok := runtimeSnapshotFromHeartbeat(hb)
			if !ok {
				return
			}
			s.registeredRuntimes[fallback.RuntimeID] = fallback
			s.registrationPending = true
		}
		age := now.Sub(s.lastRuntimeSnapshotSync)
		// Allow tick jitter, and never resume a stale observation after sleep.
		compact = s.compactPresence && !s.registrationPending && age < 25*time.Second
		if age < runtimeSnapshotHeartbeatMinInterval || (compact && age < 14*time.Second) {
			compact = false
			return
		}
		s.lastRuntimeSnapshotSync = now
		version = s.registrationVersion
		if !compact {
			name = s.registeredDeviceName
			runtimes = sortedRuntimeSnapshots(s.registeredRuntimes)
		}
	})
	if err != nil {
		return err
	}
	if compact {
		err = p.sendPresence(ctx)
		if err == nil {
			return nil
		}
		// Recover a failed pulse before the server expires the observation.
		// A sibling worker must never reset the cadence of a newer report.
		_ = p.withState(context.WithoutCancel(ctx), func(s *planeState) {
			if s.lastRuntimeSnapshotSync.Equal(now) {
				s.lastRuntimeSnapshotSync = now.Add(-10 * time.Second)
			}
		})
		var failure httpStatusError
		if !errors.As(err, &failure) {
			return err
		}
		switch failure.StatusCode {
		case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
			p.setPresenceStream(ctx, false)
		case http.StatusConflict:
		default:
			return err
		}
		if err = p.withState(ctx, func(s *planeState) {
			version = s.registrationVersion
			s.lastRuntimeSnapshotSync = now
			s.registrationPending = true
			name = s.registeredDeviceName
			runtimes = sortedRuntimeSnapshots(s.registeredRuntimes)
		}); err != nil {
			return err
		}
	}
	if len(runtimes) == 0 {
		return nil
	}
	if err = p.postRuntimeSnapshot(ctx, runtimes, name); err == nil {
		p.confirmRegistration(ctx, version)
	}
	return err
}
