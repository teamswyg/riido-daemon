package main

import (
	"context"
	"io"
	"time"

	"github.com/teamswyg/riido-daemon/internal/cliui"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (c contextIO) runAuthLogin(raw []string) error {
	requestID := contextcli.NewRequestID()
	args, settings, cliErr := c.parseSettings(raw, contextcli.ArgSpec{Bools: []string{"--desktop", "--browser", "--with-token", "--reauth"}})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), requestID, cliErr)
	}
	if args.Help {
		printAuthUsage(c.stderr)
		return nil
	}
	chosen := 0
	for _, flag := range []string{"--desktop", "--browser", "--with-token"} {
		if args.Bool(flag) {
			chosen++
		}
	}
	if chosen > 1 {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "로그인 방법은 하나만 고르세요", browserLoginFollowUp(args)))
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodePermissionDenied, "에이전트 실행에서는 사용자 로그인을 할 수 없습니다", "에이전트는 실행 capability로만 조회합니다"))
	}
	if args.Bool("--with-token") {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUnsupported, "이 로그인 방법은 아직 지원하지 않습니다", browserLoginFollowUp(args)))
	}
	if args.HasValue("--auth-origin") {
		next := loginFollowUp(args)
		if args.JSON {
			next = "riido auth login --browser"
		}
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "로그인은 로그인 방법으로 선택하세요", next))
	}
	args.AuthOrigin, args.AuthOriginSource = userauth.AuthOriginBrowser, "login_method"
	if args.Bool("--desktop") {
		args.AuthOrigin = userauth.AuthOriginDesktop
	}
	if args.NoInput {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeAuthRequired, "로그인에는 브라우저 또는 Desktop과 OS 사용자 확인이 필요합니다", "대화형 터미널에서 "+loginFollowUp(args)+" 을 실행하세요"))
	}
	if cliErr := checkUserOptions(args); cliErr != nil {
		return c.fail(args.JSON, requestID, cliErr)
	}
	if !args.HasValue("--timeout") {
		args.Timeout = 5 * time.Minute
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	var result standalonecli.LoginResult
	if args.AuthOrigin == userauth.AuthOriginBrowser && !args.Bool("--reauth") {
		result, err = session.ResumeBrowserLogin(ctx)
	}
	if err == nil && !result.Reused {
		c.loginNotice(args.JSON, loginDeviceNotice(currentDaemonHostOS()))
		result, err = session.Login(ctx)
	}
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	result.Profile = args.Profile
	if err := settings.store.ActivateAuthOrigin(ctx, settings.resolved, args.AuthOrigin); err != nil {
		result.Warnings = append(result.Warnings, "auth_origin_selection_not_saved")
		result.NextAction = "RIIDO_CLI_API_URL을 이 응답의 api_origin으로 지정한 후 riido whoami --profile " + args.Profile + " --auth-origin " + args.AuthOrigin + " 를 실행하세요"
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(requestID, result),
		terminalOrJSON(func(w io.Writer, term cliui.Terminal) { renderLoginResult(w, term, result) }))
}

func checkUserOptions(args contextcli.Args) *contextcli.CLIError {
	if args.Workspace != "" || args.Cursor != "" {
		return contextcli.Fail(contextcli.CodeUnsupported, "현재 사용자 조회에는 --workspace 또는 --cursor를 지정할 수 없습니다", "로그인 시 승인한 범위에서 작업 ID와 --team-id를 사용하세요")
	}
	return nil
}

func loginDeviceNotice(goos string) string {
	if goos == "windows" {
		return "Windows 확인 창이 뜨면 그곳에서 본인 확인을 진행하세요. 터미널에 암호를 입력하지 마세요."
	}
	return "이 기기 확인 창(Touch ID 또는 암호)이 뜨면 승인해 주세요"
}
