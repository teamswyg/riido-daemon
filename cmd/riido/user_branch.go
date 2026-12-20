package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (c contextIO) runUserBranch(raw []string) error {
	requestID := contextcli.NewRequestID()
	args, cliErr := c.parseUserWorkArgs(raw, contextcli.ArgSpec{MaxPositionals: 1, Values: []string{"--team-id", "--locator-version"}}, true)
	if cliErr != nil {
		return c.fail(wantsJSON(raw), requestID, cliErr)
	}
	if args.Help {
		printWorkUsage(c.stderr)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUnsupported, "Git 브랜치명 조회는 사용자 모드에서 지원합니다", "사용자 터미널에서 riido work branch를 실행하세요"))
	}
	if len(args.Positionals) != 1 || args.HasValue("--cursor") {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "작업 키, ID 또는 URL 한 개가 필요합니다", "riido work branch --help"))
	}
	id, team, cliErr := relatedWorkTarget(args, args.Positionals[0])
	if cliErr != nil {
		return c.fail(args.JSON, requestID, cliErr)
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	version, err := relatedReadVersion(ctx, session, &args, id, team)
	if err != nil {
		return c.fail(args.JSON, requestID, workReadError(args, err))
	}
	name, err := session.Branch(ctx, userapi.WorkReferenceRequest{Reference: id, TeamID: team, WorkspaceID: args.Workspace, LocatorVersion: version})
	if err != nil {
		return c.fail(args.JSON, requestID, workReadError(args, err))
	}
	if !validGitBranchName(name) {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeDataIntegrity, "작업에 저장된 Git 브랜치명을 사용할 수 없습니다", "Riido에서 이 작업의 브랜치명을 확인하세요"))
	}
	env := contextcli.NewEnvelope(requestID, map[string]any{"mode": "user", "branchName": name})
	return c.succeed(args.JSON, env, func(w io.Writer, _ any) { fmt.Fprintln(w, name) })
}

// The output is consumed verbatim by the terminal and Git. Reject invalid
// branch names instead of silently rewriting the server's value.
func validGitBranchName(name string) bool {
	if name == "" || name == "HEAD" || name == "@" || strings.HasPrefix(name, "-") || strings.HasSuffix(name, ".") || strings.ContainsAny(name, " ~^:?*[\\") || strings.Contains(name, "..") || strings.Contains(name, "@{") || cliui.Safe(name) != name {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}
