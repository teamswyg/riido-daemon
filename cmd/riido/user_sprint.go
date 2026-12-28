package main

import (
	"context"
	"fmt"
	"io"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const (
	sprintCurrentUsage = "riido sprint current --team-id <ID> [--json]"
	sprintListUsage    = "riido sprint list --team-id <ID> [--page N] [--limit N] [--json]"
	sprintGetUsage     = "riido sprint get <ID> --team-id <ID> [--json]"
)

func runSprint(c contextIO, raw []string) error {
	requestID := contextcli.NewRequestID()
	if len(raw) > 0 && isHelpArg(raw[0]) {
		fmt.Fprintln(c.stderr, sprintListUsage+"\n"+sprintCurrentUsage+"\n"+sprintGetUsage)
		for _, cmd := range sprintWrites {
			fmt.Fprintln(c.stderr, cmd.usage())
		}
		return nil
	}
	if len(raw) > 0 {
		for _, cmd := range sprintWrites {
			if cmd.name == raw[0] {
				return cmd.run(c, raw[1:])
			}
		}
	}
	if len(raw) == 0 || raw[0] != "get" && raw[0] != "list" && raw[0] != "current" {
		return c.fail(wantsJSON(raw), requestID, contextcli.Fail(contextcli.CodeUsage, "스프린트 명령을 확인하세요", "riido sprint --help"))
	}
	list := raw[0] == "list"
	current := raw[0] == "current"
	spec := contextcli.ArgSpec{Values: []string{"--team-id"}}
	usage := sprintGetUsage
	switch {
	case list:
		usage = sprintListUsage
		spec.AllowLimit = true
		spec.Values = append(spec.Values, "--page")
	case current:
		usage = sprintCurrentUsage
	default:
		spec.MaxPositionals = 1
	}
	args, cliErr := c.parseArgs(raw[1:], spec)
	if cliErr != nil {
		return c.fail(wantsJSON(raw), requestID, cliErr)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, usage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUnsupported, "스프린트 조회는 개인 CLI에서 사용할 수 있습니다", usage))
	}
	team := args.Value("--team-id")
	if !workChangeID.MatchString(team) || !list && !current && (len(args.Positionals) != 1 || !workChangeID.MatchString(args.Positionals[0])) {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "대상 팀과 스프린트 ID를 확인하세요", usage))
	}
	if args.HasValue("--cursor") || !list && args.HasValue("--limit") {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "이 조회에서 사용할 수 없는 페이지 옵션입니다", usage))
	}
	page := userapi.ActivityPagination{Page: "1", Limit: "20"}
	if args.HasValue("--page") {
		page.Page = args.Value("--page")
	}
	if args.HasValue("--limit") {
		page.Limit = args.Value("--limit")
	}
	if !userapi.ValidSprintPagination(page) {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "페이지 또는 조회 개수를 확인하세요", usage))
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	if list {
		p, err := session.SprintList(ctx, team, page)
		if err != nil {
			return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
		}
		p.Count = len(p.Sprints)
		return c.succeed(args.JSON, contextcli.NewEnvelope(requestID, p), func(w io.Writer, _ any) {
			for _, item := range p.Sprints {
				fmt.Fprintf(w, "%s  %s  %s  %s\n", cliui.Safe(item.ID), cliui.Safe(item.State), cliui.Safe(item.Title), sprintPeriod(item.StartDate, item.EndDate))
			}
			if len(p.Sprints) == 0 {
				fmt.Fprintln(w, "표시할 스프린트이 없습니다.")
			}
			if *p.Meta.CurrentPage < *p.Meta.LastPage {
				fmt.Fprintf(w, "다음 페이지: --page %d\n", *p.Meta.CurrentPage+1)
			}
		})
	}
	sprintID := ""
	if !current {
		sprintID = args.Positionals[0]
	}
	item, err := session.SprintGet(ctx, team, sprintID)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(requestID, item), func(w io.Writer, _ any) {
		if item == nil {
			fmt.Fprintln(w, "현재 진행 중인 스프린트가 없습니다.")
			return
		}
		fmt.Fprintf(w, "%s  %s\n%s\n", cliui.Safe(item.ID), cliui.Safe(item.Title), sprintPeriod(item.StartDate, item.EndDate))
		if item.Description != "" {
			fmt.Fprintln(w, cliui.Safe(item.Description))
		}
		if item.Tasks != nil && item.Completed != nil {
			fmt.Fprintf(w, "완료 작업  %d / %d\n", *item.Completed, *item.Tasks)
		}
	})
}
