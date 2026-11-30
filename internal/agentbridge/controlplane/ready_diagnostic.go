package controlplane

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
)

// ReadyFailureDiagnostic renders only known categories and bounded scalar values.
// It never includes Error(), URLs, response bodies, or assignment authority.
func ReadyFailureDiagnostic(err error) string {
	phase := "unknown"
	var phased interface{ ReadyFailurePhase() string }
	if errors.As(err, &phased) {
		switch value := phased.ReadyFailurePhase(); value {
		case "assignment_lookup", "ready_report", "acknowledgement_validation":
			phase = value
		}
	}
	reason := readyFailureReason(err)
	diagnostic := "phase=" + phase + " cause=" + reason
	var status interface{ HTTPStatusCode() int }
	if errors.As(err, &status) && status.HTTPStatusCode() >= 100 && status.HTTPStatusCode() <= 599 {
		diagnostic += fmt.Sprintf(" http_status=%d", status.HTTPStatusCode())
	}
	var correlated interface{ RequestCorrelationID() string }
	if errors.As(err, &correlated) {
		id := correlated.RequestCorrelationID()
		if _, decodeErr := hex.DecodeString(id); len(id) == 32 && decodeErr == nil {
			diagnostic += " request_id=" + id
		}
	}
	return diagnostic
}

func readyFailureReason(err error) string {
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "deadline_exceeded"
	}
	var classified interface{ ReadyFailureReason() string }
	if errors.As(err, &classified) {
		switch reason := classified.ReadyFailureReason(); reason {
		case "authority_missing", "event_identity_invalid", "assignment_lease_invalid":
			return reason
		}
	}
	var status interface{ HTTPStatusCode() int }
	if errors.As(err, &status) && status.HTTPStatusCode() >= 100 && status.HTTPStatusCode() <= 599 {
		return "http_error"
	}
	var syntax *json.SyntaxError
	var mismatch *json.UnmarshalTypeError
	if errors.As(err, &syntax) || errors.As(err, &mismatch) {
		return "response_decode_failed"
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "unexpected_eof"
	}
	var transport net.Error
	if errors.As(err, &transport) {
		return "transport_error"
	}
	return "unknown"
}
