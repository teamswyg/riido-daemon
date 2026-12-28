package userauth

import (
	"errors"
	"testing"
)

// Only the server's explicit refusal proves that nothing was saved.
func TestDocumentServerReplacingRequiresExplicitRefusal(t *testing.T) {
	refusal := `{"extensions":{"code":"service_unavailable","reason":"document_provider_replacing"}}`
	for _, tc := range []struct {
		name, errors string
		status       int
		transport    error
		want         string
	}{
		{"refused", refusal, 200, nil, "DOCUMENT_SERVER_REPLACING"},
		{"http 503", refusal, 503, nil, "WORK_CHANGE_UNCONFIRMED"},
		{"lost reply", refusal, 200, errors.New("reset"), "WORK_CHANGE_UNCONFIRMED"},
		{"other reason", `{"extensions":{"code":"service_unavailable","reason":"document_provider_unavailable"}}`, 200, nil, "WORK_CHANGE_UNCONFIRMED"},
		{"no reason", `{"extensions":{"code":"service_unavailable"}}`, 200, nil, "WORK_CHANGE_UNCONFIRMED"},
		{"other code", `{"extensions":{"code":"internal","reason":"document_provider_replacing"}}`, 200, nil, "WORK_CHANGE_UNCONFIRMED"},
		{"mixed errors", refusal + `,{"extensions":{"code":"internal"}}`, 200, nil, "WORK_CHANGE_UNCONFIRMED"},
		{"conflict", `{"extensions":{"code":"conflict","reason":"revision_conflict"}}`, 200, nil, "WORK_CHANGE_CONFLICT"},
	} {
		for _, field := range []string{"applyCLIWorkChange", "applyCLIMeetingEdit"} {
			_, err := changeResult([]byte(`{"errors":[`+tc.errors+`]}`), tc.status, tc.transport, field, nil)
			var got *Error
			if !errors.As(err, &got) || got.Code != tc.want {
				t.Errorf("%s %s: got %v, want %s", field, tc.name, err, tc.want)
			}
		}
	}
}
