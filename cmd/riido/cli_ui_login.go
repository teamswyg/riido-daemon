package main

import (
	"fmt"
	"io"
	"slices"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

// loginNoticeTerminal is where login progress goes: a person's terminal on
// stderr, never --json output, pipes or agent runs.
func (c contextIO) loginNoticeTerminal(jsonOut bool) cliui.Terminal {
	if jsonOut {
		return cliui.Plain
	}
	return humanTerminal(c.stderr)
}

// loginNotice prints one progress line so a person knows what the browser or
// OS confirmation is waiting for. The authorization URL is never printed: it
// carries the state and PKCE values.
func (c contextIO) loginNotice(jsonOut bool, message string) {
	term := c.loginNoticeTerminal(jsonOut)
	if !term.Interactive {
		return
	}
	fmt.Fprintf(c.stderr, "%s %s\n", term.ApprovalSignal("next"), message)
}

// Only flows that keep the terminal waiting for authorization use this notice.
func (c contextIO) approvalWaitNotice(jsonOut bool) func() {
	return func() {
		if !jsonOut {
			c.signal("waiting", "브라우저에서 승인하면 자동으로 이어집니다. 대기를 중단하려면 Ctrl+C를 누르세요.")
		}
	}
}

// renderLoginResult follows `gh auth login`: one success line with the
// account, then where it applies and what to do next.
func renderLoginResult(w io.Writer, term cliui.Terminal, result standalonecli.LoginResult) {
	account := result.Identity.Email
	if result.Identity.Username != "" {
		if account != "" {
			account = result.Identity.Username + " (" + account + ")"
		} else {
			account = result.Identity.Username
		}
	}
	if account == "" {
		account = result.Identity.ID
	}
	args := contextcli.Args{Options: contextcli.Options{Profile: result.Profile, AuthOrigin: result.AuthOrigin}}
	if result.Reused {
		fmt.Fprintf(w, "%s %s 계정으로 이미 로그인되어 있어요.\n", term.ApprovalSignal("done"), term.Bold(cliui.Safe(account)))
		fmt.Fprintf(w, "  계정을 바꾸려면 %s --reauth 를 실행하세요.\n", browserLoginFollowUp(args))
	} else {
		fmt.Fprintf(w, "%s 로그인했어요: %s\n", term.ApprovalSignal("done"), term.Bold(cliui.Safe(account)))
	}
	server := apiHost(result.APIOrigin)
	if result.Profile != "" {
		server += " (" + result.Profile + ")"
	}
	fmt.Fprintf(w, "  - 서버: %s\n", cliui.Safe(server))
	fmt.Fprintf(w, "  - 로그인 방식: %s\n", authOriginLabel(result.AuthOrigin))
	for _, warning := range result.Warnings {
		fmt.Fprintf(w, "%s %s\n", term.ApprovalSignal("warning"), loginWarningText(warning))
	}
	if slices.Contains(result.Warnings, "auth_origin_selection_not_saved") {
		fmt.Fprintf(w, "\n%s 로그인할 때와 같은 서버 설정으로 계정을 확인하세요.\n  %s\n", term.Accent("→"), userFollowUp(args, "whoami"))
		return
	}
	if result.NextAction != "" {
		fmt.Fprintf(w, "%s %s\n", term.ApprovalSignal("warning"), cliui.Safe(result.NextAction))
		return
	}
	next := userFollowUp(args, "workspace list")
	fmt.Fprintf(w, "\n%s 워크스페이스 확인\n  %s\n", term.Accent("→"), next)
}

// loginWarningText explains the warnings Service.Login can return; unknown
// codes are shown as they are so none is hidden.
func loginWarningText(code string) string {
	switch code {
	case "previous_grant_revocation_failed":
		return "이전 로그인을 서버에서 철회하지 못했어요. 이전 로그인이 아직 유효할 수 있어요 (previous_grant_revocation_failed)"
	case "auth_origin_selection_not_saved":
		return "로그인 방식 선택을 설정에 저장하지 못했어요 (auth_origin_selection_not_saved)"
	}
	return cliui.Safe(code)
}
