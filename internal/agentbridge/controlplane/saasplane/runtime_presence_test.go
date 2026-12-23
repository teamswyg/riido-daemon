package saasplane

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
)

func TestNegotiatedPresenceIdleAndRollback(t *testing.T) {
	var full, small, status atomic.Int32
	status.Store(204)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var fields map[string]any
		if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
			t.Error(err)
		}
		switch r.URL.Path {
		case "/v1/daemon/runtime-snapshot":
			full.Add(1)
			if fields["runtimes"] == nil {
				t.Error("missing registration")
			}
			_, _ = w.Write([]byte("{}"))
		case "/v1/daemon/runtime-presence":
			small.Add(1)
			if fields["runtimes"] != nil || fields["pid"] != float64(7) || r.Header.Get("X-Riido-Device-Secret") != "secret" {
				t.Error("invalid compact request")
			}
			w.WriteHeader(int(status.Load()))
		default:
			t.Error("unexpected path")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	p, err := New(Config{BaseURL: server.URL, DaemonID: "daemon-1", DeviceID: "device-1", DeviceSecret: "secret", AssignmentEvents: true, PID: 7, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx := context.Background()
	if err = p.RegisterRuntime(ctx, runtimeSnapshotRegistration()); err != nil {
		t.Fatal(err)
	}
	p.setPresenceStream(ctx, true)
	tick := func(delta time.Duration) {
		t.Helper()
		if err := p.withState(ctx, func(s *planeState) { s.lastRuntimeSnapshotSync = s.lastRuntimeSnapshotSync.Add(-delta) }); err != nil {
			t.Fatal(err)
		}
		if err := p.Heartbeat(ctx, controlplane.RuntimeHeartbeat{RuntimeID: "daemon-1:codex"}); err != nil {
			t.Fatal(err)
		}
	}
	for range 12 {
		tick(5 * time.Second)
	}
	if full.Load() != 1 || small.Load() != 4 {
		t.Fatalf("idle full=%d compact=%d", full.Load(), small.Load())
	}
	if err = p.RegisterRuntime(ctx, runtimeSnapshotRegistration()); err != nil || full.Load() != 2 {
		t.Fatalf("registration %v", err)
	}
	status.Store(409)
	tick(15 * time.Second)
	if full.Load() != 3 {
		t.Fatal("missing state did not re-register")
	}
	status.Store(404)
	tick(15 * time.Second)
	tick(5 * time.Second)
	if full.Load() != 5 {
		t.Fatal("old replica did not restore legacy cadence")
	}
	p.setPresenceStream(ctx, true)
	p.setPresenceStream(ctx, false)
	tick(5 * time.Second)
	if full.Load() != 6 {
		t.Fatal("disconnected stream suppressed liveness")
	}
}
