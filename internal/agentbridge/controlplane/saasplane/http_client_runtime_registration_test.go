package saasplane

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
)

func TestPlaneRegistersClaudeModelInventory(t *testing.T) {
	fake := &fakeAssignmentServer{
		t:             t,
		deviceID:      "example-device",
		deviceSecret:  "synthetic-device-secret",
		requestCounts: map[string]int{},
	}
	plane, err := New(Config{
		BaseURL:      (&url.URL{Scheme: "http", Host: "example.invalid"}).String(),
		DaemonID:     "example-daemon",
		DeviceID:     fake.deviceID,
		DeviceSecret: fake.deviceSecret,
		HTTPClient:   &http.Client{Transport: runtimeRegistrationHandlerTransport{http.HandlerFunc(fake.handle)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer plane.Close()

	registration := controlplane.RuntimeRegistration{
		DaemonID:   "example-daemon",
		RuntimeID:  "example-daemon:claude",
		Provider:   "claude",
		DeviceName: "Example laptop",
		Models: []controlplane.RuntimeModel{
			{ModelID: "haiku", Label: "Haiku"},
			{ModelID: "opus", Label: "Opus"},
			{ModelID: "sonnet", Label: "Sonnet"},
		},
	}
	wantModels := []RuntimeModelRecord{
		{ModelID: "haiku", Label: "Haiku"},
		{ModelID: "opus", Label: "Opus"},
		{ModelID: "sonnet", Label: "Sonnet"},
	}
	for i, phase := range []string{"startup", "refreshed"} {
		t.Run(phase, func(t *testing.T) {
			if i > 0 {
				registration.Models = append(registration.Models, controlplane.RuntimeModel{
					ModelID: "claude-sonnet-example", Label: "Claude Sonnet Example",
				})
				wantModels = append(wantModels, RuntimeModelRecord{
					ModelID: "claude-sonnet-example", Label: "Claude Sonnet Example",
				})
			}
			if err := plane.RegisterRuntime(t.Context(), registration); err != nil {
				t.Fatal(err)
			}
			if len(fake.runtimeSnapshots) != i+1 {
				t.Fatalf("snapshot count = %d, want %d", len(fake.runtimeSnapshots), i+1)
			}
			runtimes := fake.runtimeSnapshots[i].Runtimes
			if len(runtimes) != 1 || runtimes[0].RuntimeID != registration.RuntimeID || runtimes[0].Kind != "claude_code" {
				t.Fatalf("Claude runtime snapshot = %+v", runtimes)
			}
			if !reflect.DeepEqual(runtimes[0].Models, wantModels) {
				t.Fatalf("Claude model inventory = %+v, want %+v", runtimes[0].Models, wantModels)
			}
		})
	}
}

// Keep the HTTP serialization and handler checks without opening a listener.
type runtimeRegistrationHandlerTransport struct {
	handler http.Handler
}

func (transport runtimeRegistrationHandlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	recorder := httptest.NewRecorder()
	transport.handler.ServeHTTP(recorder, req)
	return recorder.Result(), nil
}

func TestPlaneRegistersRuntimeSnapshotWithDeviceCredential(t *testing.T) {
	fake := &fakeAssignmentServer{
		t:             t,
		deviceID:      "device-1",
		deviceSecret:  "rdev-secret",
		requestCounts: map[string]int{},
	}
	startedAt := time.Now().Add(-2 * time.Minute).UTC()
	plane, err := New(Config{
		BaseURL:      (&url.URL{Scheme: "http", Host: "example.invalid"}).String(),
		DaemonID:     "daemon-1",
		DeviceID:     "device-1",
		DeviceSecret: "rdev-secret",
		Profile:      "development",
		AppVersion:   "v0.0.13",
		PID:          4321,
		StartedAt:    startedAt,
		HTTPClient:   &http.Client{Transport: runtimeRegistrationHandlerTransport{http.HandlerFunc(fake.handle)}},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer plane.Close()

	err = plane.RegisterRuntime(context.Background(), runtimeSnapshotRegistration())
	if err != nil {
		t.Fatalf("RegisterRuntime: %v", err)
	}
	if len(fake.runtimeSnapshots) != 1 {
		t.Fatalf("runtime snapshots = %+v", fake.runtimeSnapshots)
	}
	assertRuntimeSnapshotIdentity(t, fake.runtimeSnapshots[0], startedAt)
	assertRuntimeSnapshotRuntime(t, fake.runtimeSnapshots[0].Runtimes)
	model := fake.runtimeSnapshots[0].Runtimes[0].Models[0]
	if !slices.Equal(model.ReasoningEfforts, []string{"medium", "high"}) || model.DefaultReasoningEffort != "medium" {
		t.Fatalf("runtime snapshot did not report model reasoning effort: %+v", model)
	}
}

func runtimeSnapshotRegistration() controlplane.RuntimeRegistration {
	return controlplane.RuntimeRegistration{
		DaemonID:   "daemon-1",
		RuntimeID:  "daemon-1:codex",
		Provider:   "codex",
		DeviceName: "주윤의 MacBook",
		Models: []controlplane.RuntimeModel{
			{
				ModelID: "gpt-5.5", Label: "gpt-5.5", IsDefault: true,
				ReasoningEfforts: []string{"medium", "high"}, DefaultReasoningEffort: "medium",
			},
		},
		Capabilities: map[string]bool{
			"provider.codex.requires_experimental_opt_in": true,
		},
		CapabilityAttributes: map[string]string{
			"provider.codex.provider_version": "codex-cli 0.133.0",
		},
	}
}
