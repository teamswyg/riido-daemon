package main

import (
	"context"
	"fmt"
	"io"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

const backlogSectionsUsage = "riido backlog sections --team-id <ID> [--json]"

func runBacklog(c contextIO, raw []string) error {
	id := contextcli.NewRequestID()
	if len(raw) > 0 && isHelpArg(raw[0]) {
		fmt.Fprintln(c.stderr, backlogSectionsUsage+"\n"+backlogListUsage)
		for _, cmd := range backlogWrites {
			fmt.Fprintln(c.stderr, cmd.usage())
		}
		return nil
	}
	if len(raw) > 0 {
		if raw[0] == "get" {
			return c.runInspect("backlog", raw[1:])
		}
		if raw[0] == "list" {
			return runBacklogList(c, raw[1:])
		}
		for _, cmd := range backlogWrites {
			if cmd.name == raw[0] {
				return cmd.run(c, raw[1:])
			}
		}
	}
	if len(raw) == 0 || raw[0] != "sections" {
		return c.fail(wantsJSON(raw), id, contextcli.Fail(contextcli.CodeUsage, "백로그 명령을 확인하세요", backlogSectionsUsage))
	}
	args, e := c.parseArgs(raw[1:], contextcli.ArgSpec{Values: []string{"--team-id"}})
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, backlogSectionsUsage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "개인 CLI에서 팀의 백로그 섹션을 볼 수 있습니다", backlogSectionsUsage))
	}
	team := args.Value("--team-id")
	if !workChangeID.MatchString(team) {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "팀 ID를 지정하세요", backlogSectionsUsage))
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	sections, err := session.BacklogSections(ctx, team)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, sections), func(w io.Writer, _ any) {
		for _, section := range sections {
			name := section.Name
			if name == "" {
				name = "기본 섹션"
			}
			fmt.Fprintf(w, "%s  %s\n", cliui.Safe(section.ID), cliui.Safe(name))
		}
		if len(sections) == 0 {
			fmt.Fprintln(w, "표시할 백로그 섹션이 없습니다.")
		}
	})
}
