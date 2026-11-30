package supervisor

import (
	"context"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

type readyDiagnosticFixtureError struct{ beforeRetry func() }

func (readyDiagnosticFixtureError) Error() string {
	return "secret lease, response body, and private URL"
}
func (readyDiagnosticFixtureError) ReadyFailurePhase() string { return "ready_report" }
func (readyDiagnosticFixtureError) HTTPStatusCode() int       { return 403 }
func (e readyDiagnosticFixtureError) RetryableReady() bool {
	if e.beforeRetry != nil {
		e.beforeRetry()
	}
	return true
}

type readyDiagnosticReporter struct {
	*reporterProbe
	onStart func()
	failure error
}

func (r *readyDiagnosticReporter) StartTask(context.Context, string) error {
	if r.onStart != nil {
		r.onStart()
	}
	return r.failure
}

func TestReadyCancellationRetainsLastReportDiagnostic(t *testing.T) {
	for _, boundary := range []string{"during_ready_report", "before_retry_wait"} {
		t.Run(boundary, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			failure := readyDiagnosticFixtureError{}
			reporter := &readyDiagnosticReporter{reporterProbe: newReporterProbe()}
			if boundary == "during_ready_report" {
				reporter.onStart = cancel
			} else {
				failure.beforeRetry = cancel
			}
			reporter.failure = failure
			a := &Actor{cfg: Config{Reporter: reporter}}
			result := resultForActivationError(a.acknowledgeReady(ctx, "task"))
			if result.Status != agentbridge.ResultCancelled {
				t.Fatal("Ready cancellation status changed")
			}
			for _, want := range []string{"phase=ready_report", "cause=cancelled", "http_status=403", "attempts=1"} {
				if !strings.Contains(result.Error, want) {
					t.Fatalf("%s missing %q: %s", boundary, want, result.Error)
				}
			}
		})
	}
}

func TestReadyLastReportCannotChangeTerminalStatus(t *testing.T) {
	failure := &readyAcknowledgementFailure{cause: context.DeadlineExceeded, lastReportErr: context.Canceled, attempts: 1}
	if result := resultForActivationError(failure); result.Status != agentbridge.ResultFailed {
		t.Fatalf("last report changed the deadline outcome: %s", result.Status)
	}
}

func TestReadyFailurePreservesSafeCauseInTerminalResult(t *testing.T) {
	failure := &readyAcknowledgementFailure{cause: readyDiagnosticFixtureError{}, blocked: true}
	result := resultForActivationError(failure)
	for _, want := range []string{"phase=ready_report", "cause=http_error", "http_status=403"} {
		if !strings.Contains(result.Error, want) {
			t.Fatalf("terminal diagnostic missing %q: %s", want, result.Error)
		}
	}
	if strings.Contains(result.Error, "secret") || strings.Contains(result.Error, "private URL") {
		t.Fatal("terminal diagnostic exposed raw underlying error")
	}
}

func TestReadyFailurePreservesCancellationCause(t *testing.T) {
	result := resultForActivationError(&readyAcknowledgementFailure{cause: context.Canceled})
	if !strings.Contains(result.Error, "cause=cancelled") {
		t.Fatalf("cancellation diagnostic: %s", result.Error)
	}
}
