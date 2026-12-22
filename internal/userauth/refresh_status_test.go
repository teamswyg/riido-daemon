package userauth

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestInstallationPolicyResponse(t *testing.T) {
	for _, tt := range []struct {
		status     int
		code, want string
		retry      bool
	}{
		{503, "installation_policy_unknown", "INSTALLATION_POLICY_UNKNOWN", true},
		{403, "installation_blocked", "INSTALLATION_BLOCKED", false},
		{503, "installation_blocked", "HTTP_ERROR", true},
		{403, "installation_policy_unknown", "REQUEST_REJECTED", false},
		{503, "temporarily_unavailable", "HTTP_ERROR", true},
		{http.StatusBadRequest, "invalid_grant", "REAUTH_REQUIRED", false},
	} {
		err := oauthError(tt.status, []byte(`{"error":"`+tt.code+`","error_description":"never-print-this"}`))
		var e *Error
		if !errors.As(err, &e) || e.Code != tt.want || e.StatusCode != tt.status || e.Retryable != tt.retry || strings.Contains(err.Error(), "never-print-this") {
			t.Errorf("%s = %#v", tt.code, err)
		}
		if errors.Is(err, ErrReauthRequired) != (tt.code == "invalid_grant") {
			t.Error("unexpected session reset")
		}
	}
}
