package saasplane

import (
	"context"
	"time"
)

// Presence belongs to one validated SSE connection. A missing capability,
// disconnect or old replica restores full reports without touching lease timers.
func (p *Plane) setPresenceStream(ctx context.Context, enabled bool) {
	_ = p.withState(ctx, func(s *planeState) {
		s.compactPresence = enabled && p.cfg.PID > 0 && !p.cfg.StartedAt.IsZero()
		if s.compactPresence && s.lastRuntimeSnapshotSync.IsZero() {
			s.lastRuntimeSnapshotSync = time.Now()
		}
	})
}

func (p *Plane) confirmRegistration(ctx context.Context, version uint64) {
	_ = p.withState(ctx, func(s *planeState) {
		if version != s.registrationVersion {
			// A late older POST could have replaced newer registration facts.
			s.registrationPending = true
			return
		}

		s.registrationPending = false
		if s.compactPresence {
			s.lastRuntimeSnapshotSync = time.Now()
		}
	})
}

func (p *Plane) sendPresence(ctx context.Context) error {
	return p.postJSON(ctx, "/v1/daemon/runtime-presence", struct {
		DaemonID   string    `json:"daemon_id"`
		Profile    string    `json:"profile"`
		PID        int       `json:"pid"`
		StartedAt  time.Time `json:"started_at"`
		AppVersion string    `json:"app_version"`
	}{p.cfg.DaemonID, p.cfg.Profile, p.cfg.PID, p.cfg.StartedAt, p.cfg.AppVersion}, nil)
}
