package saasplane

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	assignmentcontract "github.com/teamswyg/riido-contracts/assignment"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
)

func TestPresenceNegotiationEndsWithStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Riido-Runtime-Presence", "v1")
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: assignments\ndata: {\"schema_version\":%q,\"agent_ids\":[]}\n\n", assignmentEventsSchema)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	p, err := New(Config{BaseURL: srv.URL, DaemonID: "daemon-1", DeviceID: "device-1", DeviceSecret: "secret", AssignmentEvents: true, PID: 1, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p.AssignmentNotifications(ctx)
	seen := func() bool {
		var compact bool
		if err := p.withState(t.Context(), func(s *planeState) { compact = s.compactPresence }); err != nil {
			t.Fatal(err)
		}
		return compact
	}
	deadline := time.Now().Add(2 * time.Second)
	for !seen() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !seen() {
		t.Fatal("stream did not enable presence")
	}
	cancel()
	p.stopAssignmentNotifications()
	if seen() {
		t.Fatal("closed stream kept compact mode")
	}
}

func TestCompactPresenceNeverSkipsLease(t *testing.T) {
	fake := newFakeAssignmentServer(t)
	fake.bindings = []assignmentcontract.AgentRuntimeBinding{codexRuntimeBinding("jykim1")}
	fake.enqueue(queuedHTTPAssignment("asn-1", "test"))
	p := newRuntimeBindingPlane(t, fake, func(c *Config) { c.PID = 1; c.StartedAt = time.Now() })
	ctx := t.Context()
	req, err := p.ClaimTask(ctx, "daemon-1:codex")
	if err != nil || req == nil {
		t.Fatal(err)
	}
	if err := p.StartTask(ctx, req.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.RegisterRuntime(ctx, runtimeSnapshotRegistration()); err != nil {
		t.Fatal(err)
	}
	p.setPresenceStream(ctx, true)
	for range 3 {
		if err := p.Heartbeat(ctx, controlplane.RuntimeHeartbeat{RuntimeID: "daemon-1:codex", RunningTaskIDs: []string{req.ID}}); err != nil {
			t.Fatal(err)
		}
	}
	if len(fake.heartbeats) != 3 || len(fake.runtimeSnapshots) != 1 {
		t.Fatal("presence changed active lease cadence")
	}
}
