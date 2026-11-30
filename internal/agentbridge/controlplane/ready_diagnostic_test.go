package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
)

type untrustedReadyDiagnostic struct{}

func (untrustedReadyDiagnostic) Error() string                { return "private response and lease" }
func (untrustedReadyDiagnostic) ReadyFailurePhase() string    { return "private-phase" }
func (untrustedReadyDiagnostic) ReadyFailureReason() string   { return "private-cause" }
func (untrustedReadyDiagnostic) HTTPStatusCode() int          { return 999999 }
func (untrustedReadyDiagnostic) RequestCorrelationID() string { return "private-request" }

func TestReadyDiagnosticRejectsUntrustedFields(t *testing.T) {
	if got := ReadyFailureDiagnostic(untrustedReadyDiagnostic{}); got != "phase=unknown cause=unknown" {
		t.Fatalf("untrusted diagnostic escaped whitelist: %s", got)
	}
}

func TestReadyDiagnosticClassifiesWrappedDependencyFailures(t *testing.T) {
	for _, test := range []struct {
		name  string
		err   error
		cause string
	}{
		{"cancel", context.Canceled, "cancelled"},
		{"deadline", context.DeadlineExceeded, "deadline_exceeded"},
		{"transport", &net.DNSError{Err: "private-host", Name: "private-host"}, "transport_error"},
		{"json syntax", &json.SyntaxError{Offset: 1}, "response_decode_failed"},
		{"json type", &json.UnmarshalTypeError{Value: "private-value"}, "response_decode_failed"},
		{"eof", io.EOF, "unexpected_eof"},
		{"unexpected eof", io.ErrUnexpectedEOF, "unexpected_eof"},
		{"unknown", errors.New("private-error"), "unknown"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := ReadyFailureDiagnostic(fmt.Errorf("private-path: %w", test.err))
			if !strings.Contains(got, "cause="+test.cause) || strings.Contains(got, "private") {
				t.Fatalf("dependency diagnostic: %s", got)
			}
		})
	}
}
