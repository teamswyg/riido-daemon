package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestUserAuthStatusHints(t *testing.T) {
	args := contextcli.Args{Options: contextcli.Options{Profile: "production", AuthOrigin: "desktop"}}
	for _, tt := range []struct {
		err  error
		part string
	}{
		{&userauth.Error{Code: "INSTALLATION_POLICY_UNKNOWN", StatusCode: 503}, "기기 연결 상태"},
		{&userauth.Error{Code: "INSTALLATION_BLOCKED", StatusCode: 403}, "차단"},
		{&userauth.Error{Code: "HTTP_ERROR", StatusCode: 503}, "인증 서버"},
		{&userauth.Error{Code: "HTTP_ERROR"}, "네트워크"},
		{&userauth.Error{Code: "INVALID_RESPONSE"}, "인증 응답"},
		{&userauth.Error{Code: "REQUEST_REJECTED", StatusCode: 400}, "인증 요청"},
		{userapi.ErrInvalidResponse, "API 응답"},
		{userapi.ErrUnavailable, "사용자 API"},
	} {
		r := userAuthErrorFor(args, fmt.Errorf("never-print-this: %w", tt.err))
		if !strings.Contains(r.Message, tt.part) || strings.Contains(r.Message+r.NextAction, "never-print-this") || strings.Contains(r.NextAction, "auth login") {
			t.Errorf("%s: %#v", tt.part, r)
		}
		if !errors.Is(tt.err, userapi.ErrUnavailable) && strings.Contains(r.NextAction, "doctor") && !strings.Contains(r.NextAction, "--profile production --auth-origin desktop") {
			t.Errorf("selectors lost: %v", r)
		}
	}
}
