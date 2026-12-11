package main

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const dashboardUsage = "riido workspace dashboard --workspace <ID> --team-id <ID> --from YYYY-MM-DD [--through YYYY-MM-DD] [--page N] [--limit N] [--json]"

func runWorkspaceDashboard(c contextIO, raw []string) error {
	id := contextcli.NewRequestID()
	a, cliErr := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, AllowLimit: true, Values: []string{"--team-id", "--from", "--through", "--page"}})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), id, cliErr)
	}
	if a.Help {
		fmt.Fprintln(c.stderr, dashboardUsage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "관리자 개인 CLI로 로그인하세요.", dashboardUsage))
	}
	q := userapi.DashboardRequest{WorkspaceID: a.Workspace, TeamID: a.Value("--team-id"), From: a.Value("--from"), Through: a.Value("--through"), Page: 1, Limit: 20}
	if !a.HasValue("--through") {
		q.Through = q.From
	}
	if a.HasValue("--page") {
		q.Page, _ = strconv.Atoi(a.Value("--page"))
	}
	if a.HasValue("--limit") {
		q.Limit, _ = strconv.Atoi(a.Value("--limit"))
	}
	if a.HasValue("--cursor") || !q.Valid() {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUsage, "워크스페이스·팀 ID, 조회 날짜와 페이지를 확인하세요.", dashboardUsage))
	}
	svc, err := c.openUserSession(a)
	if err != nil {
		return c.fail(a.JSON, id, userAuthErrorFor(a, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), a.Timeout)
	defer cancel()
	v, err := svc.Dashboard(ctx, q)
	if err != nil {
		return c.fail(a.JSON, id, userAuthErrorFor(a, err))
	}
	return c.succeed(a.JSON, contextcli.NewEnvelope(id, v), func(w io.Writer, _ any) {
		fmt.Fprintf(w, "팀 %s · 생성일 %s ~ %s (UTC)\n", v.TeamID, v.From, v.Through)
		fmt.Fprintf(w, "진행 전 %d · 진행 중 %d · 완료 %d\n마감 임박 %d · 기한 초과 %d · 백로그 %d · 대기함 %d\n", v.NotStarted, v.InProgress, v.Completed, v.DueSoon, v.Overdue, v.Backlogs, v.Intakes)
		labels := map[string]string{"notStarted": "진행 전", "inProgress": "진행 중", "completed": "완료"}
		for _, row := range v.Tasks {
			fmt.Fprintf(w, "%s  %s  %s\n", oneLine(row.KeyNumber), labels[row.Status], oneLine(row.Title))
		}
		if v.NextPage != nil {
			fmt.Fprintf(w, "다음 페이지  --page %d\n", *v.NextPage)
		}
	})
}
