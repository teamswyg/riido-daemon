package main

import (
	"context"
	"fmt"
	"io"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const orgChangeUsage = `riido workspace admin-change <동작> --workspace <관리 중인 ID> [--json]
  workspace-create | workspace-rename  --name <이름>
  workspace-delete
  team-create  --name <이름> --team-key <키>  (비공개 팀)
  team-rename  --team-id <ID> --name <이름>
  team-delete  --team-id <ID>
  member-invite  --email <이메일> --role <admin|manager|member>
  member-role  --member-id <워크스페이스 멤버 ID> --role <admin|manager|member>
생성과 이름 변경은 터미널에서 확인합니다. 삭제와 멤버 변경은 5분 안에 브라우저에서 승인하세요.`
const orgStatusUsage = "riido workspace admin-status --request-id <요청 ID> [--json]"

func runOrganizationCommand(c contextIO, raw []string, status bool) error {
	id := contextcli.NewRequestID()
	usage := orgChangeUsage
	spec := contextcli.ArgSpec{MaxPositionals: 1, Values: []string{"--name", "--team-id", "--team-key", "--member-id", "--role", "--email"}}
	if status {
		usage = orgStatusUsage
		spec = contextcli.ArgSpec{Values: []string{"--request-id"}}
	}
	a, cliErr := c.parseArgs(raw, spec)
	if cliErr != nil {
		return c.fail(wantsJSON(raw), id, cliErr)
	}
	if a.Help {
		fmt.Fprintln(c.stderr, usage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "조직 변경은 개인 CLI에서 관리자 계정으로 요청하세요.", usage))
	}
	invalid := func() error {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUsage, "조직 변경 대상과 옵션을 확인하세요.", usage))
	}
	for _, f := range spec.Values {
		if a.HasValue(f) && a.Value(f) == "" {
			return invalid()
		}
	}
	var input userapi.OrganizationInput
	if status {
		if a.HasValue("--workspace") || !userapi.ValidOrgRequestID(a.Value("--request-id")) {
			return invalid()
		}
	} else {
		if len(a.Positionals) != 1 || !a.HasValue("--workspace") {
			return invalid()
		}
		input = userapi.OrganizationInput{Action: a.Positionals[0], WorkspaceID: a.Workspace, TeamID: a.Value("--team-id"), TeamKey: a.Value("--team-key"), MemberID: a.Value("--member-id"), Name: a.Value("--name"), Email: a.Value("--email"), Role: a.Value("--role")}
		if !input.Valid() {
			return invalid()
		}
	}
	s, err := c.openUserSession(a)
	if err != nil {
		return c.fail(a.JSON, id, userAuthErrorFor(a, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), userWriteTimeout(a, c.canDecide(a)))
	defer cancel()
	var result *userapi.OrganizationChange
	if status {
		result, err = s.OrganizationStatus(ctx, a.Value("--request-id"))
	} else {
		result, err = s.OrganizationChange(ctx, input, false)
		if err == nil && result != nil && result.State == "pending" && !a.NoInput && !a.JSON {
			question := c.organizationPreview(input)
			target := standalonecli.TerminalTarget{Action: input.Action, Request: result.RequestID}
			var done bool
			var e error
			if c.canDecide(a) {
				done, e = s.TryTerminalDecision(ctx, target, c.confirmDecision(ctx, question+" (y/N)", false))
			}
			if e != nil {
				return c.decisionError(e)
			}
			if done {
				result, err = s.OrganizationStatus(ctx, target.Request)
				if err != nil || result == nil || result.State != "applied" {
					return c.decisionError(standalonecli.ErrDecisionUnknown)
				}
				c.signal("done", "변경을 완료했습니다.")
			} else {
				c.signal("next", "브라우저에서 같은 계정으로 승인하세요.")
				s.OpenOrganizationDecision(ctx, result)
			}
		}
	}
	if err != nil {
		return c.fail(a.JSON, id, userAuthErrorFor(a, err))
	}
	return c.succeed(a.JSON, contextcli.NewEnvelope(id, result), func(w io.Writer, _ any) {
		fmt.Fprintf(w, "%s · %s · %s\n", result.WorkspaceID, result.Action, result.State)
		if result.ApprovalURL != "" {
			fmt.Fprintf(w, "같은 계정으로 5분 안에 승인하세요.\n%s\n%s\n", result.ApprovalURL, userFollowUp(a, "workspace admin-status --request-id "+result.RequestID))
		}
		if result.CreatedWorkspaceID != "" {
			fmt.Fprintf(w, "새 워크스페이스 %s\n", result.CreatedWorkspaceID)
		}
		if result.State == "unknown" {
			fmt.Fprintln(w, "다시 요청하기 전에 설정에서 결과를 확인하세요.")
		}
	})
}
