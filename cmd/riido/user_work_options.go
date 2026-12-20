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
	if len(raw) > 0 && raw[0] == "workspace-members" {
		return c.runInspect(raw[0], raw[1:])
	}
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
	switch q.Kind {
	case "teams", "project-teams", "projects", "milestones":
		if args.HasValue("--team-id") {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "워크스페이스 목록에는 팀 ID를 지정할 수 없습니다", "--team-id를 빼고 --workspace로 조회하세요"))
		}
	case "members", "statuses", "labels", "priorities", "estimates":
		if !args.HasValue("--team-id") && settings != nil {
			q.TeamID = settings.resolved.Team
		}
		if q.TeamID == "" {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "이 목록은 팀 ID가 필요합니다", "work options teams로 팀 ID를 찾아 --team-id로 지정하세요"))
		}
	}
	if q.WithUpdatedAt && q.Kind != "projects" && q.Kind != "milestones" {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "--with-updated-at는 projects와 milestones에서만 사용할 수 있습니다", "--with-updated-at를 빼고 다시 조회하세요"))
	}
	q.Page, _ = strconv.Atoi(pagination.Page)
	q.Limit, _ = strconv.Atoi(pagination.Limit)
	if !q.Valid() || !pagination.Valid() || args.HasValue("--cursor") {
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
