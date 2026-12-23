package saasplane

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
)

type startupDeadlineTransport struct{ calls int }

func (d *startupDeadlineTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	d.calls++
	if d.calls == 1 {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		<-req.Context().Done()
		return nil, req.Context().Err()
	}
	return assignmentFixtureTransport.RoundTrip(req)
}

func TestDeviceStartupRecoversSnapshotDeadline(t *testing.T) {
	fake := newFakeAssignmentServer(t)
	fake.deviceID = "device-1"
	fake.deviceSecret = "rdev-secret"
	transport := &startupDeadlineTransport{}
	p, err := New(Config{BaseURL: fake.URL(), DaemonID: "daemon-1", DeviceID: fake.deviceID, DeviceSecret: fake.deviceSecret, HTTPClient: &http.Client{Transport: transport}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.cfg.RequestTimeout = 100 * time.Millisecond
	registrations := []controlplane.RuntimeRegistration{runtimeSnapshotRegistration(), {RuntimeID: "daemon-1:claude", Provider: "claude"}}
	if err = p.RegisterRuntimeBatch(t.Context(), registrations); err != nil {
		t.Fatal(err)
	}
	if transport.calls != 2 || len(fake.runtimeSnapshots) != 1 || len(fake.runtimeSnapshots[0].Runtimes) != 2 {
		t.Fatalf("calls=%d snapshots=%d", transport.calls, len(fake.runtimeSnapshots))
	}
	fake.failNext("/v1/daemon/runtime-snapshot", 1, http.StatusForbidden)
	if err = p.RegisterRuntimeBatch(t.Context(), registrations); err == nil || transport.calls != 3 {
		t.Fatalf("must not retry denied registration: %v calls=%d", err, transport.calls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err = p.RegisterRuntimeBatch(ctx, registrations); err == nil || transport.calls != 3 {
		t.Fatal("retried cancelled startup")
	}
}
