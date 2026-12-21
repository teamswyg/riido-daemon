package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const (
	commentOrigin        = "프로젝트와 목표의 댓글·답글은 --locator-version 2 --workspace <ID>를 지정하세요. 작업 ID에는 --team-id가 필요하며 --workspace도 함께 지정할 수 있습니다. 서버가 댓글과 답글에 CLI 출처를 자동으로 표시합니다."
	commentTarget        = " --work <KEY|ID> [--workspace <WORKSPACE-ID>] [--team-id <TEAM-ID>]"
	commentOptions       = " --idempotency-key <KEY> [--dry-run] [--json]"
	commentCreateOptions = " --body <TEXT> [--input-format text|html] [--once] (--idempotency-key <KEY>|--request-id <ID>) [--dry-run] [--json]"
	commentAddUsage      = "riido comment add" + commentTarget + commentCreateOptions
	commentReplyUsage    = "riido comment reply" + commentTarget + " --parent-id <COMMENT-ID>" + commentCreateOptions
	commentUpdateUsage   = "riido comment update" + commentTarget + " --comment-id <ID> --body <TEXT>" + commentOptions
	commentDeleteUsage   = "riido comment delete" + commentTarget + " --comment-id <ID>" + commentOptions
	commentReactUsage    = "riido comment react" + commentTarget + " --comment-id <ID> --emoji <EMOJI>" + commentOptions
	commentUsage         = commentAddUsage + "\n" + commentReplyUsage + "\n" + commentUpdateUsage + "\n" + commentDeleteUsage + "\n" + commentReactUsage
)

func runComment(c contextIO, raw []string) error {
	requestID := contextcli.NewRequestID()
	fail := func(e *contextcli.CLIError) error { return c.fail(wantsJSON(raw), requestID, e) }
	if len(raw) == 0 || isHelpArg(raw[0]) {
		fmt.Fprintln(c.stderr, commentUsage, "\n"+commentOrigin)
		return nil
	}
	action := raw[0]
	values := []string{"--work", "--team-id", "--idempotency-key"}
	var usage string
	switch action {
	case "add":
		values = append(values, "--locator-version", "--input-format", "--request-id")
		usage = commentAddUsage
		values = append(values, "--body")
	case "reply":
		values = append(values, "--locator-version", "--input-format", "--request-id")
		usage = commentReplyUsage
		values = append(values, "--parent-id", "--body")
	case "update":
		usage = commentUpdateUsage
		values = append(values, "--comment-id", "--body")
	case "react":
		usage = commentReactUsage
		values = append(values, "--comment-id", "--emoji")
	case "delete":
		usage = commentDeleteUsage
		values = append(values, "--comment-id")
	default:
		return fail(contextcli.Fail(contextcli.CodeUsage, "댓글 명령을 확인하세요", commentUsage))
	}
	args, err := c.parseUserWorkArgs(raw[1:], contextcli.ArgSpec{Values: values, Bools: []string{"--dry-run", "--once"}}, true)
	if err != nil {
		return fail(err)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, usage, "\n"+commentOrigin)
		return nil
	}
	dryRun := args.Bool("--dry-run")
	if c.environment().Mode == contextcli.ModeAgent {
		return fail(contextcli.Fail(contextcli.CodeUnsupported, "댓글 변경은 사용자 모드에서 실행하세요", "사용자 프로필로 실행하세요"))
	}

	target, team, err := scopedWorkTarget(args, args.Value("--work"), true)
	if err != nil {
		return fail(err)
	}
	body, key := args.Value("--body"), args.Value("--idempotency-key")
	format := args.Value("--input-format")
	if args.HasValue("--input-format") && format != "text" && format != "html" {
		return fail(contextcli.Fail(contextcli.CodeUsage, "댓글 본문 형식은 text 또는 html입니다", usage))
	}
	if args.HasValue("--request-id") {
		alias := args.Value("--request-id")
		if args.HasValue("--idempotency-key") && key != alias {
			return fail(contextcli.Fail(contextcli.CodeUsage, "댓글 요청 ID와 중복 방지 키가 다릅니다", usage))
		}
		key = alias
	}
	if (action != "delete" && action != "react" && strings.TrimSpace(body) == "") || (action == "react" && strings.TrimSpace(args.Value("--emoji")) == "") || key == "" || (action == "reply" && args.Value("--parent-id") == "") || ((action == "delete" || action == "update" || action == "react") && args.Value("--comment-id") == "") {
		return fail(contextcli.Fail(contextcli.CodeUsage, "댓글 변경에 필요한 입력을 확인하세요", usage))
	}
	service, openErr := c.openUserSession(args)
	if openErr != nil {
		return fail(userAuthErrorFor(args, openErr))
	}
	timeout := args.Timeout
	if !dryRun && !args.HasValue("--timeout") {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if args.Bool("--once") && !dryRun {
		if (action != "add" && action != "reply") || !c.canDecide(args) {
			return fail(contextcli.Fail(contextcli.CodeUsage, "한 번만 허용하려면 개인 터미널에서 댓글 또는 답글을 작성하세요.", usage))
		}
		service = service.WithOneTimeConfirmation(c.confirmDecision(ctx, fmt.Sprintf("작업 %q에 내 이름으로 댓글을 한 번 작성할까요? (y/N)", target), false))
	}
	result, writeErr := service.ChangeComment(ctx, target, team, args.Workspace, userauth.CommentWrite{WorkspaceLocator: args.Value("--locator-version") == "2", Emoji: args.Value("--emoji"), Action: strings.ToUpper(action), Body: body, InputFormat: format, Key: key, ParentID: args.Value("--parent-id"), CommentID: args.Value("--comment-id")}, dryRun)
	if writeErr != nil {
		if isDecisionError(writeErr) {
			return c.decisionError(writeErr)
		}
		var remote *userauth.Error
		if errors.As(writeErr, &remote) {
			switch remote.Code {
			case "COMMENT_DENIED":
				return fail(contextcli.Fail(contextcli.CodePermissionDenied, "현재 계정으로 이 댓글을 변경할 권한이 없습니다", "로그인 계정과 작업 멤버십을 확인하세요"))
			case "COMMENT_INVALID":
				return fail(contextcli.Fail(contextcli.CodeUsage, "댓글 입력이나 중복 방지 키를 확인하세요", "재시도할 때는 첫 요청의 본문과 키를 사용하세요"))
			case "COMMENT_NOT_CONFIRMED":
				return fail(contextcli.Fail(contextcli.CodeUnavailable, "댓글 변경 결과를 확인할 수 없습니다", "동일한 --idempotency-key와 본문으로 재시도하세요"))
			}
		}
		return fail(userAuthErrorFor(args, writeErr))
	}
	env := contextcli.NewEnvelope(requestID, result)
	if dryRun && (action == "add" || action == "reply" || action == "update") {
		env.Warnings = append(env.Warnings, contextcli.Warning{Code: "COMMENT_SOURCE", Message: "서버가 본문 끝에 CLI 출처를 자동으로 표시합니다."})
	}
	return c.succeed(args.JSON, env, func(w io.Writer, _ any) {
		if result.Emoji != "" {
			if result.DryRun {
				fmt.Fprintf(w, "반응 미리보기 · 작업 %q · 댓글 %q · %s\n", result.WorkID, result.TargetCommentID, result.Emoji)
			} else {
				fmt.Fprintf(w, "댓글 %q에 %s 반응을 남겼습니다.\n", result.CommentID, result.Emoji)
			}
			return
		}
		if result.DryRun {
			if result.TargetCommentID != "" {
				fmt.Fprintf(w, "%s · 댓글 %s\n", action, result.TargetCommentID)
			}
			if result.ParentID != "" {
				fmt.Fprintf(w, "답글 · 원본 댓글 %s\n", result.ParentID)
			}
			fmt.Fprintf(w, "댓글 미리보기 · 작업 %q · 계정 %q\n%q\n", result.WorkID, result.AccountID, body)
			return
		}
		fmt.Fprintf(w, "%s · 댓글 ID %s\n", action, result.CommentID)
	})
}
