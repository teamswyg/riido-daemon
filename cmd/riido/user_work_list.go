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

func (c contextIO) runUserWorkList(sub workCommand, raw []string) error {
	requestID := contextcli.NewRequestID()
	args, cliErr := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, AllowLimit: true, Values: []string{"--team-id", "--member-id", "--status-id", "--label-id"}})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), requestID, cliErr)
	}
	if args.Help {
		printWorkUsage(c.stderr)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUnsupported, "사용자 모드에서 팀 작업 목록을 볼 수 있습니다", "사용자 터미널에서 실행하세요"))
	}
	q := userapi.TeamWorkListRequest{WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), Mine: sub == workCommandMine, MemberID: args.Value("--member-id"), StatusID: args.Value("--status-id"), LabelID: args.Value("--label-id"), Limit: 20, Cursor: args.Cursor}
	if args.HasValue("--limit") {
		q.Limit, _ = strconv.Atoi(args.Value("--limit"))
		if strconv.Itoa(q.Limit) != args.Value("--limit") {
			q.Limit = 0
		}
	}
	for _, flag := range []string{"--member-id", "--label-id", "--status-id", "--cursor"} {
		if args.HasValue(flag) && args.Value(flag) == "" {
			return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "빈 옵션 값을 사용할 수 없습니다", flag+" 옵션을 확인하세요"))
		}
	}
	if !q.Valid() {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "워크스페이스와 팀 ID, 필터 또는 페이지 값을 확인하세요", "riido work "+string(sub)+" --help"))
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	page, err := session.TeamWorkList(ctx, q)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(requestID, map[string]any{"mode": "user", "workList": page}), func(w io.Writer, _ any) {
		for _, item := range page.Items {
			key := item.Key
			if key == "" {
				key = item.ID
			}
			fmt.Fprintf(w, "%s  %s\n", cliui.Safe(key), cliui.Safe(item.Title))
		}
		if len(page.Items) == 0 {
			fmt.Fprintln(w, "조건에 맞는 작업이 없습니다.")
		}
		if page.NextCursor != nil {
			fmt.Fprintf(w, "다음 페이지: --cursor %s\n", *page.NextCursor)
		}
	})
}
