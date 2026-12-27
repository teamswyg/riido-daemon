package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func TestLoginResultTerminalView(t *testing.T) {
	var buf bytes.Buffer
	result := standalonecli.LoginResult{
		APIOrigin: "https://monolith.api.riido.io", AuthOrigin: "browser", Profile: "staging",
		Identity: userapi.Identity{ID: "u1", Email: "me@example.com", Username: "yoo\x1b[2J"},
	}
	renderLoginResult(&buf, cliui.Terminal{Interactive: true, Width: 100}, result)
	out := buf.String()
	for _, part := range []string{"✓ 로그인했어요: yoo\\x1b[2J (me@example.com)", "서버: monolith.api.riido.io (staging)", "로그인 방식: 브라우저", "riido workspace list"} {
		if !strings.Contains(out, part) {
			t.Fatalf("login view missing %q:\n%s", part, out)
		}
	}
	if strings.Contains(out, "\x1b[2J") {
		t.Fatal("control sequence not escaped")
	}
}

// Login progress stays off pipes and JSON output.
func TestLoginNoticesStayOffPipes(t *testing.T) {
	var stderr bytes.Buffer
	c := contextIO{stderr: &stderr}
	c.loginNotice(false, "x")
	c.approvalWaitNotice(false)()
	c.approvalWaitNotice(true)()
	if stderr.Len() != 0 {
		t.Fatalf("unexpected progress on pipe: %q", stderr.String())
	}
	if c.loginNoticeTerminal(true).Interactive {
		t.Fatal("--json must stay plain")
	}
}

// Warnings from a successful login stay visible on the terminal view.
func TestLoginResultShowsWarnings(t *testing.T) {
	var buf bytes.Buffer
	renderLoginResult(&buf, cliui.Terminal{Interactive: true, Width: 100}, standalonecli.LoginResult{
		Identity: userapi.Identity{ID: "u1"}, Warnings: []string{"previous_grant_revocation_failed", "other"},
	})
	out := buf.String()
	if !strings.Contains(out, "previous_grant_revocation_failed") || !strings.Contains(out, "이전 로그인") || !strings.Contains(out, "! other") {
		t.Fatalf("warnings missing:\n%s", out)
	}
}

func TestWindowsAuthorizationLoginNotice(t *testing.T) {
	got := loginDeviceNotice("windows")
	if !strings.Contains(got, "Windows") || strings.Contains(got, "Touch ID") ||
		!strings.Contains(got, "터미널에 암호를 입력하지 마세요") {
		t.Fatalf("unexpected Windows login notice: %s", got)
	}
	for _, platform := range []string{"darwin", "linux"} {
		if strings.Contains(loginDeviceNotice(platform), "Windows") {
			t.Errorf("unexpected login notice change on %s", platform)
		}
	}
}
