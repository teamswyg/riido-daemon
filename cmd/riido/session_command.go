package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const sessionUsage = "riido session <link|heartbeat|release|push> --work <KEY|ID> [--workspace <ID>] [--thread-id <ID>] [--lease-id <ID>] [--summary <TEXT>] [--wait] [--once] [--idempotency-key <KEY>] [--dry-run] [--json]"

// Background renewals must stay silent. An explicit one-time extension is
// interactive only when the caller can confirm at a foreground terminal.
func sessionRequiresNoInput(args contextcli.Args, action string) bool {
	return args.NoInput || args.JSON || action == "heartbeat" && (!args.Bool("--once") || args.Bool("--dry-run"))
}

func runExternalSession(c contextIO, raw []string) error {
	id := contextcli.NewRequestID()
	fail := func(e *contextcli.CLIError) error { return c.fail(wantsJSON(raw), id, e) }
	if len(raw) == 0 || isHelpArg(raw[0]) {
		fmt.Fprintln(c.stderr, sessionUsage)
		return nil
	}
	action := raw[0]
	if action != "link" && action != "heartbeat" && action != "release" && action != "push" {
		return fail(contextcli.Fail(contextcli.CodeUsage, "외부 세션 명령을 확인하세요", sessionUsage))
	}
	args, usageErr := c.parseCPWorkArgs(raw[1:], contextcli.ArgSpec{Values: []string{"--work", "--thread-id", "--lease-id", "--idempotency-key", "--summary"}, Bools: []string{"--dry-run", "--wait", "--once"}, UseWorkspace: true})
	if usageErr != nil {
		return fail(usageErr)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, sessionUsage)
		return nil
	}
	key, lease := args.Value("--idempotency-key"), args.Value("--lease-id")
	if !args.HasValue("--idempotency-key") {
		key = id
	}
	summary, wait := args.Value("--summary"), args.Bool("--wait")
	validationAction := action
	if action == "push" {
		validationAction = "heartbeat"
	}
	if (action == "push") != userauth.ValidSessionSummary(summary) || action != "push" && (summary != "" || wait) || !userauth.ValidSessionWriteOperation(validationAction, key, lease) || len(args.Positionals) != 0 {
		return fail(contextcli.Fail(contextcli.CodeUsage, "link는 lease ID 없이 실행하세요. push에는 기존 lease ID와 요약이 필요합니다. heartbeat와 release에는 기존 lease ID가 필요합니다.", sessionUsage))
	}
	work, team, usageErr := userCPWorkTarget(args)
	if usageErr != nil {
		return fail(usageErr)
	}
	dry := args.Bool("--dry-run")
	if c.environment().Mode == contextcli.ModeAgent {
		return fail(contextcli.Fail(contextcli.CodeUnsupported, "외부 세션 변경은 사용자 터미널의 브라우저 승인이 필요합니다", "사용자 터미널에서 --no-input 없이 실행하세요"))
	}
	args.NoInput = sessionRequiresNoInput(args, action)
	once := args.Bool("--once") && !dry
	if once && !c.canDecide(args) {
		return fail(contextcli.Fail(contextcli.CodeUsage, "개인 터미널에서 외부 세션 작업을 확인하세요.", sessionUsage))
	}
	s, err := c.openUserSession(args)
	if err != nil {
		return fail(userAuthErrorFor(args, err))
	}
	timeout := args.Timeout
	if !dry && !args.HasValue("--timeout") {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if once {
		label := map[string]string{"link": "세션 연결", "heartbeat": "연결 연장", "release": "연결 해제", "push": "실행 정보 전송"}[raw[0]]
		if label == "" {
			return fail(contextcli.Fail(contextcli.CodeUsage, "세션 작업을 확인하세요.", sessionUsage))
		}
		s = s.WithOneTimeConfirmation(c.confirmDecision(ctx, fmt.Sprintf("작업 %q에 %s 작업을 한 번 허용할까요? (y/N)", work, label), false))
	}
	out, err := s.ChangeExternalSession(ctx, args.Workspace, work, team, args.Value("--thread-id"), action, key, lease, summary, dry, wait)
	if isDecisionError(err) {
		return c.decisionError(err)
	}
	if err != nil {
		if out.Job != nil {
			pollErr := jobCommandError(args, err)
			pollErr.NextAction = "이미 접수된 작업을 다시 확인하세요: riido job status " + out.Job.ID
			return fail(pollErr)
		}
		if errors.Is(err, userapi.ErrAmbiguousWorkReference) {
			return fail(contextcli.Fail(contextcli.CodeConflict, "작업이나 스레드를 한 개로 정할 수 없습니다", "riido thread list --work 로 확인하고 --thread-id 및 작업 범위를 지정하세요"))
		}
		var remote *userauth.Error
		if errors.As(err, &remote) {
			switch remote.Code {
			case "LEASE_LOST":
				return fail(contextcli.Fail(contextcli.CodeLeaseLost, "외부 세션 lease가 만료됐거나 소유자가 다릅니다", "사용을 마친 외부 세션에서 기존 lease를 release하세요"))
			case "SESSION_CONFLICT":
				return fail(contextcli.Fail(contextcli.CodeConflict, "세션이 사용 중이거나 중복 방지 키의 요청이 다릅니다", "실행 상태와 요청을 확인하세요"))
			case "SESSION_NOT_AUTHORIZED":
				return fail(contextcli.Fail(contextcli.CodePermissionDenied, "세션 작업 승인이 유효하지 않습니다", "현재 CLI 계정과 브라우저 계정 및 작업 권한을 확인하세요"))
			case "SESSION_NOT_CONFIRMED", "HTTP_ERROR", "INVALID_RESPONSE":
				return fail(contextcli.Fail(contextcli.CodeUnavailable, "세션 변경 결과를 확인할 수 없습니다", "같은 요청으로 --idempotency-key "+key+"를 지정해 재시도하세요"))
			}
		}
		return fail(userAuthErrorFor(args, err))
	}
	var data any = out
	if out.Job != nil {
		data = out.Job
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, data), func(w io.Writer, _ any) {
		if out.DryRun {
			fmt.Fprintf(w, "미리보기 · %s · 작업 %s · 스레드 %s · 계정 %s\n", action, out.WorkID, out.ThreadID, out.AccountID)
			return
		}
		if out.Job != nil {
			fmt.Fprintf(w, "동기화 작업 %s · %s\n", out.Job.ID, out.Job.State)
			return
		}
		fmt.Fprintf(w, "%s · 스레드 %s · lease %s · %s · 갱신 시각 한도 %s\n", action, out.ThreadID, out.Lease.LeaseID, out.Lease.State, localTime(out.Lease.ExpiresAt).Format(localStampLayout))
	})
}
