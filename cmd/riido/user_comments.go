package main

import (
	"context"
	"strconv"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (c contextIO) runUserComments(sub workCommand, raw []string) error {
	if hasScopeCommentOptions(raw) {
		return c.runUserScopeComments(sub, raw)
	}
	requestID := contextcli.NewRequestID()
	args, cliErr := c.parseUserWorkArgs(raw, contextcli.ArgSpec{MaxPositionals: 1, Values: []string{"--team-id", "--comment-id", "--view", "--page", "--locator-version"}, AllowLimit: sub == workCommandComments}, true)
	if cliErr != nil {
		return c.fail(wantsJSON(raw), requestID, cliErr)
	}
	if !validReadView(args) {
		return c.fail(args.JSON, contextcli.NewRequestID(), contextcli.Fail(contextcli.CodeUsage, "--view compact 또는 full을 선택하세요", "riido work comments --help"))
	}
	if args.Help {
		printWorkUsage(c.stderr)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUnsupported, "에이전트 모드는 work replies를 지원하지 않습니다", "riido work comments <작업> --cursor <다음 커서>를 사용하세요"))
	}
	if args.WorkURL != nil {
		q, err := scopeCommentArguments(sub, args)
		if err != nil {
			return c.fail(args.JSON, requestID, err)
		}
		return c.readUserScopeComments(requestID, args, q)
	}
	work, team, parent, pagination, cliErr := userCommentArguments(sub, args)
	if cliErr != nil {
		return c.fail(args.JSON, requestID, cliErr)
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	data := map[string]any{"mode": "user"}
	var render textRenderer
	if sub == workCommandComments {
		page, err := session.Comments(ctx, work, team, pagination, args.Workspace)
		if err != nil {
			return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
		}
		// userCommentArguments validated the positive 32-bit limit used for this page.
		limit, _ := strconv.Atoi(pagination.Limit)
		data["count"] = len(page.Comments)
		data["comments"], data["meta"] = page.Comments, struct {
			*userapi.OffsetMeta
			Limit int `json:"limit"`
		}{page.Meta, limit}
		render = commentsView(c.stdout, page)
	} else {
		replies, err := session.Replies(ctx, work, team, parent, args.Workspace)
		if err != nil {
			return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
		}
		data["count"] = len(replies)
		data["replies"], data["parentCommentId"] = replies, parent
		render = repliesView(c.stdout, replies)
	}
	if args.JSON {
		key := string(sub)
		data[key], err = projectedComments(data[key], args.Value("--view") == "compact")
		if err != nil {
			return c.fail(args.JSON, requestID, userAuthErrorFor(args, userapi.ErrInvalidResponse))
		}
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(requestID, data), render)
}

func userCommentArguments(sub workCommand, args contextcli.Args) (work, team, parent string, pagination userapi.CommentPagination, cliErr *contextcli.CLIError) {
	if len(args.Positionals) != 1 {
		cliErr = contextcli.Fail(contextcli.CodeUsage, "작업 ID와 --team-id가 필요합니다", "riido work "+string(sub)+" --help")
		return work, team, parent, pagination, cliErr
	}
	if args.HasValue("--cursor") || (sub == workCommandReplies && args.HasValue("--page")) || (sub == workCommandComments && args.HasValue("--comment-id")) {
		cliErr = contextcli.Fail(contextcli.CodeUnsupported, "이 사용자 조회에서 지원하지 않는 옵션입니다", "댓글 목록은 --page와 --limit, 답글은 --comment-id를 사용하세요")
		return work, team, parent, pagination, cliErr
	}
	work, team, cliErr = userWorkTarget(args, args.Positionals[0])
	if cliErr != nil {
		return work, team, parent, pagination, cliErr
	}
	if sub == workCommandReplies {
		parent, cliErr = userCommentID(args.Value("--comment-id"))
		return work, team, parent, pagination, cliErr
	}
	pagination = userapi.CommentPagination{Page: "1", Limit: "20"}
	if args.HasValue("--page") {
		pagination.Page = args.Value("--page")
	}
	if args.HasValue("--limit") {
		pagination.Limit = args.Value("--limit")
	}
	if !pagination.Valid() {
		cliErr = contextcli.Fail(contextcli.CodeUsage, "페이지와 조회 개수를 양의 정수로 지정하고 32비트 정수 범위를 확인하세요", "riido work comments <ID> --team-id <TEAM-ID> --page 1 --limit 20")
	}
	return work, team, parent, pagination, cliErr
}

func userCommentID(raw string) (string, *contextcli.CLIError) {
	ref, cliErr := contextcli.ParseWorkRef(raw)
	if cliErr != nil {
		return "", cliErr
	}
	if ref.Kind != contextcli.WorkRefID {
		return "", contextcli.Fail(contextcli.CodeUnsupported, "현재 사용자 댓글 조회는 표시 key 대신 ID를 사용합니다", "작업, 팀, 댓글의 실제 ID를 지정하세요")
	}
	return ref.Value, nil
}
