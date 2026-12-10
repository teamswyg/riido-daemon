package acp

import (
	"context"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestACPAuthRequiredErrorReportsLoginRequired(t *testing.T) {
	for _, body := range []string{
		`{"id":2,"error":{"code":-32000,"message":"Authentication required"}}`,
		`{"id":2,"error":{"code":-32603,"message":"User is not logged in"}}`,
	} {
		d := newDriver(agentbridge.StartRequest{})
		d.provider = "gemini"
		d.expectedID = 2
		e, _, err := d.OnRaw(context.Background(), raw(body), &wireIO{})
		if err != nil || len(e) != 1 || e[0].Result.Status != agentbridge.ResultFailed ||
			!strings.Contains(e[0].Result.Error, "provider login is required") || !strings.HasPrefix(e[0].Result.Error, "gemini ") {
			t.Fatalf("%s: %+v %v", body, e, err)
		}
	}
}

func TestACPNonAuthErrorKeepsOriginalMessage(t *testing.T) {
	d := newDriver(agentbridge.StartRequest{})
	d.provider = "gemini"
	d.expectedID = 2
	e, _, _ := d.OnRaw(context.Background(), raw(`{"id":2,"error":{"code":-32602,"message":"invalid params"}}`), &wireIO{})
	if len(e) != 1 || strings.Contains(e[0].Result.Error, "login") {
		t.Fatalf("%+v", e)
	}
}
