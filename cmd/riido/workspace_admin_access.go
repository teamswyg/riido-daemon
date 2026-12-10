package main

import (
	"context"
	"fmt"
	"io"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const adminAccessUsage = "riido workspace admin-access --workspace <ID> [--team-id <ID>] [--json]"

func runWorkspaceAdminAccess(c contextIO, raw []string) error {
	id := contextcli.NewRequestID()
	args, cliErr := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, Values: []string{"--team-id"}})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), id, cliErr)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, adminAccessUsage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "개인 CLI에서 관리자 계정으로 로그인하세요.", adminAccessUsage))
	}
	team := args.Value("--team-id")
	if !userapi.ValidThreadReadID(args.Workspace) || args.HasValue("--team-id") && !userapi.ValidThreadReadID(team) {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "워크스페이스와 팀 ID를 확인하세요.", adminAccessUsage))
	}
	svc, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	a, err := svc.OrgAccess(ctx, args.Workspace, team)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, a), func(w io.Writer, _ any) {
		fmt.Fprintf(w, "워크스페이스 %s · %s\n", a.WorkspaceID, oneLine(a.WorkspaceRole))
		if a.TeamID != nil {
			fmt.Fprintf(w, "팀 %s · %s\n", *a.TeamID, oneLine(*a.TeamRole))
		}
	})
}
