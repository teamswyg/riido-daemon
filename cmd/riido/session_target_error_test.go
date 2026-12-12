package main

import (
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestExternalSessionTargetNotFoundExit(t *testing.T) {
	got := userAuthErrorFor(contextcli.Args{}, &userauth.Error{Code: "SESSION_TARGET_NOT_FOUND"})
	if got.Code != contextcli.CodeNotFound || got.ExitCode() != contextcli.ExitNotFound || got.Retryable() || got.NextAction == "" || strings.Contains(got.NextAction, "재시도") {
		t.Fatalf("unexpected recovery for missing or inaccessible session: %+v", got)
	}
}
