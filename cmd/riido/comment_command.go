package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const commentUsage = "riido comment add --work <KEY|ID> --workspace <WORKSPACE-ID>|--team-id <TEAM-ID> --body <TEXT> --idempotency-key <KEY> [--dry-run] [--json]"

func runComment(c contextIO, raw []string) error {
	requestID := contextcli.NewRequestID()
	fail := func(e *contextcli.CLIError) error { return c.fail(wantsJSON(raw), requestID, e) }
	if len(raw) == 0 || isHelpArg(raw[0]) {
		fmt.Fprintln(c.stderr, commentUsage)
		return nil
	}
	if raw[0] != "add" {
		return fail(contextcli.Fail(contextcli.CodeUsage, "댓글 명령을 확인하세요", commentUsage))
	}
	args, err := c.parseUserWorkArgs(raw[1:], contextcli.ArgSpec{Values: []string{"--work", "--team-id", "--body", "--idempotency-key"}, Bools: []string{"--dry-run"}}, true)
	if err != nil {
		return fail(err)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, commentUsage)
		return nil
	}
	dryRun := args.Bool("--dry-run")
	if c.environment().Mode == contextcli.ModeAgent || (args.NoInput && !dryRun) {
		return fail(contextcli.Fail(contextcli.CodeUnsupported, "댓글 작성은 사용자 터미널의 브라우저 승인이 필요합니다", "사용자 터미널에서 --no-input 없이 실행하세요"))
	}
	if !dryRun && runtime.GOOS != "darwin" {
		return fail(contextcli.Fail(contextcli.CodeUnsupported, "이 플랫폼은 댓글 작성 승인을 지원하지 않습니다", "지원되는 macOS CLI에서 작성하세요"))
	}
	target, team, err := userWorkTarget(args, args.Value("--work"))
	if err != nil {
		return fail(err)
	}
	body, key := args.Value("--body"), args.Value("--idempotency-key")
	if body == "" || key == "" {
		return fail(contextcli.Fail(contextcli.CodeUsage, "본문과 중복 방지 키가 필요합니다", commentUsage))
	}
	service, openErr := c.openUserSession(args)
	if openErr != nil {
		return fail(userAuthError(openErr))
	}
	timeout := args.Timeout
	if !dryRun && !args.HasValue("--timeout") {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	result, writeErr := service.AddComment(ctx, target, team, args.Workspace, body, key, dryRun)
	if writeErr != nil {
		var remote *userauth.Error
		if errors.As(writeErr, &remote) {
			switch remote.Code {
			case "COMMENT_DENIED":
				return fail(contextcli.Fail(contextcli.CodePermissionDenied, "현재 계정으로 이 작업에 댓글을 작성할 권한이 없습니다", "로그인 계정과 작업 멤버십을 확인하세요"))
			case "COMMENT_INVALID":
				return fail(contextcli.Fail(contextcli.CodeUsage, "댓글 입력이나 중복 방지 키를 확인하세요", "재시도할 때는 첫 요청의 본문과 키를 사용하세요"))
			case "COMMENT_NOT_CONFIRMED":
				return fail(contextcli.Fail(contextcli.CodeUnavailable, "댓글 작성 결과를 확인할 수 없습니다", "동일한 --idempotency-key와 본문으로 재시도하세요"))
			}
		}
		return fail(userAuthError(writeErr))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(requestID, result), func(w io.Writer, _ any) {
		if result.DryRun {
			fmt.Fprintf(w, "댓글 미리보기 · 작업 %q · 계정 %q\n%q\n", result.WorkID, result.AccountID, body)
			return
		}
		fmt.Fprintf(w, "작성한 댓글 ID: %s\n", result.CommentID)
	})
}
