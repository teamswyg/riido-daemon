package main

import (
	"context"
	"fmt"
	"io"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const backlogListUsage = "riido backlog list --team-id <ID> --section-id <ID> [--page N] [--limit 1..100] [--json]"

func runBacklogList(c contextIO, raw []string) error {
	id := contextcli.NewRequestID()
	args, parseErr := c.parseArgs(raw, contextcli.ArgSpec{AllowLimit: true, Values: []string{"--team-id", "--section-id", "--page"}})
	if parseErr != nil {
		return c.fail(wantsJSON(raw), id, parseErr)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, backlogListUsage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "백로그 목록은 개인 CLI에서 사용할 수 있습니다", backlogListUsage))
	}
	team, section := args.Value("--team-id"), args.Value("--section-id")
	page := userapi.ActivityPagination{Page: "1", Limit: "20"}
	if args.HasValue("--page") {
		page.Page = args.Value("--page")
	}
	if args.HasValue("--limit") {
		page.Limit = args.Value("--limit")
	}
	if !workChangeID.MatchString(team) || !workChangeID.MatchString(section) || !userapi.ValidIntakePagination(page) || args.HasValue("--cursor") {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "팀, 섹션과 페이지를 확인하세요", backlogListUsage))
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	result, err := session.BacklogList(ctx, team, section, page)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, result), func(w io.Writer, _ any) {
		for _, item := range result.Items {
			title := ""
			if item.Title != nil {
				title = *item.Title
			}
			fmt.Fprintf(w, "%s  %s\n", cliui.Safe(item.ID), cliui.Safe(title))
		}
		if len(result.Items) == 0 {
			fmt.Fprintln(w, "이 페이지에 백로그가 없습니다.")
		}
		if result.NextPage != nil {
			fmt.Fprintf(w, "다음 페이지: --page %d\n", *result.NextPage)
		}
	})
}
