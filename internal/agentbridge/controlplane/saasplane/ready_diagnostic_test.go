package saasplane

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	assignmentcontract "github.com/teamswyg/riido-contracts/assignment"
)

func TestReadyHTTPFailureDiagnosticPreservesSafeEvidence(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	a, _, _ := readyAcknowledgementFixture()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Riido-Request-Id", id)
		http.Error(w, "secret-body private-lease", http.StatusForbidden)
	}))
	defer server.Close()
	p := newTestPlane(t, server.URL, []AgentBinding{{AgentID: a.AgentID, RuntimeProvider: "codex"}})
	defer p.Close()
	if err := p.saveAssignmentRuntime(t.Context(), a, "daemon-1:codex"); err != nil {
		t.Fatal(err)
	}
	err := p.StartTask(t.Context(), assignmentExecutionID(a))
	if err == nil {
		t.Fatal("Ready unexpectedly accepted forbidden response")
	}
	for _, want := range []string{"phase=ready_report", "cause=http_error", "http_status=403", "request_id=" + id} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("diagnostic missing %q: %s", want, err)
		}
	}
	for _, secret := range []string{"secret-body", "private-lease", server.URL, a.LeaseToken} {
		if secret != "" && strings.Contains(err.Error(), secret) {
			t.Fatal("Ready diagnostic exposed private failure data")
		}
	}
	var report *readyReportError
	var status httpStatusError
	if !errors.As(err, &report) || report.RetryableReady() || !errors.As(err, &status) || status.StatusCode != http.StatusForbidden {
		t.Fatal("diagnostics changed permanent failure or unwrap contract")
	}
}

func TestReadyInvalidAcknowledgementDiagnosticsKeepAdmissionClosed(t *testing.T) {
	for _, test := range []struct {
		name, reason string
		mutate       func(*assignmentcontract.AgentEventResponse)
	}{
		{"event", "event_identity_invalid", func(r *assignmentcontract.AgentEventResponse) { r.Event.AgentID = "foreign-agent" }},
		{"lease", "assignment_lease_invalid", func(r *assignmentcontract.AgentEventResponse) { r.Assignment.LeaseToken = "foreign-secret" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, _, response := readyAcknowledgementFixture()
			copyAssignment := *response.Assignment
			response.Assignment = &copyAssignment
			test.mutate(&response)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, response) }))
			defer server.Close()
			p := newTestPlane(t, server.URL, []AgentBinding{{AgentID: a.AgentID, RuntimeProvider: "codex"}})
			defer p.Close()
			if err := p.saveAssignmentRuntime(t.Context(), a, "daemon-1:codex"); err != nil {
				t.Fatal(err)
			}
			err := p.StartTask(t.Context(), assignmentExecutionID(a))
			var report *readyReportError
			if !errors.As(err, &report) || report.RetryableReady() || !strings.Contains(err.Error(), "phase=acknowledgement_validation cause="+test.reason) {
				t.Fatalf("invalid acknowledgement diagnostic: %v", err)
			}
			if strings.Contains(err.Error(), "foreign-") {
				t.Fatal("Ready diagnostic exposed rejected identity")
			}
		})
	}
}

func TestReadyMissingAuthorityDiagnostic(t *testing.T) {
	server := newFakeAssignmentServer(t)
	p := newTestPlane(t, server.URL(), []AgentBinding{{AgentID: "fixture", RuntimeProvider: "codex"}})
	defer p.Close()
	err := p.StartTask(context.Background(), "missing-execution")
	if err == nil || !strings.Contains(err.Error(), "phase=assignment_lookup cause=authority_missing") {
		t.Fatalf("missing authority diagnostic: %v", err)
	}
}
