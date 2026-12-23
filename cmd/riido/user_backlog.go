package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/userapi"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

const backlogSectionsUsage = "riido backlog sections --team-id <ID> [--flat true|false] [--page N --limit N] [--query TEXT --urgent high --importance 1 --member-ids IDs --label-ids IDs --conversed true|false] [--json]"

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
	args, e := c.parseArgs(raw[1:], contextcli.ArgSpec{AllowLimit: true, Values: []string{"--team-id", "--flat", "--query", "--page", "--label-ids", "--member-ids", "--urgent", "--importance", "--conversed"}})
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
	filter, ok := sectionArgs(args)
	if !ok {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "섹션 조건을 확인하세요", backlogSectionsUsage))
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	if filter != nil {
		raw, err := session.SectionPage(ctx, team, *filter)
		if err != nil {
			return c.fail(args.JSON, id, userAuthErrorFor(args, err))
		}
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, countedPage(raw, "sections")), func(w io.Writer, _ any) {
			var p struct{ Sections []userapi.BacklogSection }
			if json.Unmarshal(raw, &p) == nil {
				for _, v := range p.Sections {
					fmt.Fprintln(w, cliui.Safe(v.ID), cliui.Safe(v.Name), cliui.Safe(v.Status))
				}
			}
		})
	}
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

func backlogFilters(a contextcli.Args) ([]string, []int) {
	var u []string
	var v []int
	if a.HasValue("--urgent") {
		u = strings.Split(a.Value("--urgent"), ",")
	}
	if a.HasValue("--importance") {
		for part := range strings.SplitSeq(a.Value("--importance"), ",") {
			n, e := strconv.Atoi(part)
			if e != nil {
				n = -1
			}
			v = append(v, n)
		}
	}
	return u, v
}

func sectionArgs(a contextcli.Args) (*userapi.SectionFilter, bool) {
	o := userapi.SectionFilter{Page: 1, Limit: 20, Query: a.Value("--query"), Conversed: a.Value("--conversed")}
	if a.HasValue("--cursor") {
		return nil, false
	}
	for k, dst := range map[string]*[]string{"--member-ids": &o.MemberIDs, "--label-ids": &o.LabelIDs} {
		if a.HasValue(k) {
			*dst = strings.Split(a.Value(k), ",")
		}
	}
	o.Urgents, o.Importances = backlogFilters(a)
	filtered := o.Query != "" || o.Conversed != "" || len(o.MemberIDs)+len(o.LabelIDs)+len(o.Urgents)+len(o.Importances) > 0
	if !filtered && !a.HasValue("--page") && !a.HasValue("--limit") && !a.HasValue("--flat") {
		return nil, true
	}
	if a.HasValue("--page") {
		o.Page, _ = strconv.Atoi(a.Value("--page"))
	}
	if a.HasValue("--limit") {
		o.Limit, _ = strconv.Atoi(a.Value("--limit"))
	}
	o.Flat = a.Value("--flat") == "true"
	for _, k := range []string{"--flat", "--conversed"} {
		if a.HasValue(k) && a.Value(k) != "true" && a.Value(k) != "false" {
			return nil, false
		}
	}
	return &o, (!filtered || !o.Flat) && o.Page > 0 && o.Limit > 0 && o.Page <= 2147483647/o.Limit
}
