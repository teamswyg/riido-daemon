package main

import (
	"context"
	"fmt"
	"io"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const integrationUsage = "riido workspace integration <github|figma|slack|google-calendar> --workspace <ID> [--open] [--json]"

func runWorkspaceIntegration(c contextIO, raw []string) error {
	id := contextcli.NewRequestID()
	a, cliErr := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Bools: []string{"--open"}})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), id, cliErr)
	}
	if a.Help {
		fmt.Fprintln(c.stderr, integrationUsage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "개인 CLI에서 워크스페이스 관리자 계정으로 로그인하세요.", integrationUsage))
	}
	if len(a.Positionals) != 1 || !userapi.ValidThreadReadID(a.Workspace) || !userapi.ValidIntegration(a.Positionals[0]) {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUsage, "워크스페이스와 연동할 서비스를 확인하세요.", integrationUsage))
	}
	svc, err := c.openUserSession(a)
	if err != nil {
		return c.fail(a.JSON, id, userAuthErrorFor(a, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), a.Timeout)
	defer cancel()
	result, err := svc.Integration(ctx, a.Workspace, a.Positionals[0], a.Bool("--open") && !a.NoInput && !a.JSON)
	if err != nil {
		return c.fail(a.JSON, id, userAuthErrorFor(a, err))
	}
	return c.succeed(a.JSON, contextcli.NewEnvelope(id, result), func(w io.Writer, _ any) {
		labels := map[string]string{"connected": "연결됨", "disconnected": "연결 안 됨", "update": "업데이트 필요", "error": "상태 확인 실패"}
		fmt.Fprintf(w, "%s · %s · %s\n연결·설정·해제  %s\n", result.WorkspaceID, result.Provider, labels[result.Status], result.SettingsURL)
	})
}
