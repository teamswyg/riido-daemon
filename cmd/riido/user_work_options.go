package main

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (c contextIO) runUserWorkOptions(raw []string) error {
	id := contextcli.NewRequestID()
	args, settings, cliErr := c.parseSettingsWithTeamDefault(raw, contextcli.ArgSpec{UseWorkspace: true, AllowLimit: true, MaxPositionals: 1, Bools: []string{"--with-updated-at"}, Values: []string{"--team-id", "--page"}}, false)
	if cliErr != nil {
		return c.fail(wantsJSON(raw), id, cliErr)
	}
	if args.Help {
		printWorkUsage(c.stderr)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "사용자 모드에서 작업 옵션을 볼 수 있습니다", "사용자 터미널에서 실행하세요"))
	}
	pagination := userapi.ActivityPagination{Page: "1", Limit: "20"}
	if args.HasValue("--page") {
		pagination.Page = args.Value("--page")
	}
	if args.HasValue("--limit") {
		pagination.Limit = args.Value("--limit")
	}
	q := userapi.WorkOptionsRequest{WithUpdatedAt: args.Bool("--with-updated-at"), WorkspaceID: args.Workspace, TeamID: args.Value("--team-id")}
	if len(args.Positionals) == 1 {
		q.Kind = args.Positionals[0]
	}
	if (q.Kind == "members" || q.Kind == "statuses" || q.Kind == "labels" || q.Kind == "priorities" || q.Kind == "estimates") && !args.HasValue("--team-id") && settings != nil {
		q.TeamID = settings.resolved.Team
	}
	q.Page, _ = strconv.Atoi(pagination.Page)
	q.Limit, _ = strconv.Atoi(pagination.Limit)
	if !q.Valid() || !pagination.Valid() || args.HasValue("--cursor") || args.HasValue("--team-id") && q.TeamID == "" {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "목록 종류와 워크스페이스·팀 또는 페이지 값을 확인하세요", "riido work options --help"))
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	page, err := session.WorkOptions(ctx, q)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"mode": "user", "workOptions": page}), func(w io.Writer, _ any) {
		for _, item := range page.Items {
			fmt.Fprintf(w, "%s  %s", cliui.Safe(item.ID), cliui.Safe(item.Name))
			if item.IsArchived != nil && *item.IsArchived {
				fmt.Fprint(w, "  (보관됨)")
			}
			if item.UpdatedAt != nil {
				fmt.Fprintf(w, "  %s", cliui.Safe(*item.UpdatedAt))
			}
			fmt.Fprintln(w)
		}
		if len(page.Items) == 0 {
			fmt.Fprintln(w, "표시할 항목이 없습니다.")
		}
		if page.NextPage != nil {
			fmt.Fprintf(w, "다음 페이지: --page %d\n", *page.NextPage)
		}
	})
}
