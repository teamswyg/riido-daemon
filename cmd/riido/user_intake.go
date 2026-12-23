package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const (
	intakeListUsage = "riido intake list --team-id <ID> [--closed] [--status open|accepted,rejected] [--urgent low,medium,high,critical] [--order asc|desc] [--label-ids <IDs>] [--created-by-ids <IDs>] [--created-at-start DATE|RFC3339] [--created-at-end DATE|RFC3339] [--view compact|full] [--page N] [--limit N] [--json]"
	intakeGetUsage  = "riido intake get <ID> --team-id <ID> [--body] [--view compact|full] [--json]"
)

func runIntake(c contextIO, raw []string) error {
	requestID := contextcli.NewRequestID()
	if len(raw) > 0 && isHelpArg(raw[0]) {
		fmt.Fprintln(c.stderr, intakeListUsage+"\n"+intakeGetUsage)
		for _, cmd := range intakeWrites {
			fmt.Fprintln(c.stderr, cmd.usage())
		}
		return nil
	}
	if len(raw) > 0 {
		for _, cmd := range intakeWrites {
			if raw[0] == cmd.name {
				return cmd.run(c, raw[1:])
			}
		}
	}
	if len(raw) == 0 || raw[0] != "get" && raw[0] != "list" {
		return c.fail(wantsJSON(raw), requestID, contextcli.Fail(contextcli.CodeUsage, "대기함 명령을 확인하세요", "riido intake --help"))
	}
	list := raw[0] == "list"
	spec := contextcli.ArgSpec{Values: []string{"--team-id", "--view"}}
	usage := intakeGetUsage
	if list {
		usage = intakeListUsage
		spec.AllowLimit = true
		spec.Values = append(spec.Values, "--created-at-start", "--created-at-end", "--page", "--order", "--status", "--urgent", "--label-ids", "--created-by-ids")
		spec.Bools = []string{"--closed"}
	} else {
		spec.MaxPositionals = 1
		spec.Bools = []string{"--body"}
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
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUnsupported, "대기함 조회는 개인 CLI에서 사용할 수 있습니다", usage))
	}
	team := args.Value("--team-id")
	if !workChangeID.MatchString(team) || !list && (len(args.Positionals) != 1 || !workChangeID.MatchString(args.Positionals[0])) {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "대상 팀과 대기 요청 ID를 확인하세요", usage))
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
	if !userapi.ValidIntakePagination(page) {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "페이지 또는 조회 개수를 확인하세요", usage))
	}
	filters, ok := intakeListFilters(args)
	filters.Start, filters.End = args.Value("--created-at-start"), args.Value("--created-at-end")
	parse := func(v string) (time.Time, bool) {
		if v == "" {
			return time.Time{}, true
		}
		at, e := time.Parse(time.DateOnly, v)
		if e != nil {
			at, e = time.Parse(time.RFC3339Nano, v)
		}
		return at, e == nil
	}
	from, fromOK := parse(filters.Start)
	until, untilOK := parse(filters.End)
	if !ok || !validReadView(args) || !fromOK || !untilOK || filters.End != "" && filters.Start != "" && from.After(until) {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "상태, 긴급도, 라벨과 작성자 ID를 확인하세요", usage))
	}
	closed := args.Bool("--closed") || (len(filters.Statuses) > 0 && filters.Statuses[0] != "open")
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	if list {
		p, err := session.IntakeList(ctx, team, page, closed, filters)
		if err != nil {
			return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
		}
		if args.Value("--view") == "compact" {
			for i := range p.Intakes {
				p.Intakes[i].CreatedBy = nil
			}
		}
		p.Count = len(p.Intakes)
		return c.succeed(args.JSON, contextcli.NewEnvelope(requestID, p), func(w io.Writer, _ any) {
			for _, item := range p.Intakes {
				fmt.Fprintf(w, "%s  %s  %s\n", cliui.Safe(item.ID), cliui.Safe(item.Status), cliui.Safe(item.Title))
			}
			if len(p.Intakes) == 0 {
				fmt.Fprintln(w, "표시할 대기 요청이 없습니다.")
			}
			if *p.Meta.CurrentPage < *p.Meta.LastPage {
				fmt.Fprintf(w, "다음 페이지: --page %d\n", *p.Meta.CurrentPage+1)
			}
		})
	}
	item, err := session.IntakeGet(ctx, team, args.Positionals[0], args.Bool("--body"))
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	if args.Value("--view") == "compact" {
		item.CreatedBy = nil
		if item.Assignee != nil {
			item.Assignee.Profile = nil
		}
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(requestID, item), func(w io.Writer, _ any) {
		fmt.Fprintf(w, "%s  %s  %s\n", cliui.Safe(item.ID), cliui.Safe(item.Status), cliui.Safe(item.Title))
		if item.Urgent != nil {
			fmt.Fprintf(w, "긴급도  %s\n", cliui.Safe(*item.Urgent))
		}
		if item.EndDate != nil {
			fmt.Fprintf(w, "기한  %s\n", cliui.Safe(*item.EndDate))
		}
		if item.Document != nil {
			writeViewSection(w, humanTerminal(w), "본문", cliui.HTMLText(*item.Document.Content))
		}
		if item.Estimate != nil {
			fmt.Fprintf(w, "추정치  %d\n", *item.Estimate)
		}
	})
}

func intakeFilters(args contextcli.Args) (userapi.IntakeFilters, bool) {
	var result userapi.IntakeFilters
	if args.HasValue("--urgent") && strings.Contains(args.Value("--urgent"), ",") {
		return result, false
	}
	return intakeListFilters(args)
}

func intakeListFilters(args contextcli.Args) (userapi.IntakeFilters, bool) {
	var result userapi.IntakeFilters
	if args.HasValue("--order") {
		result.Order = strings.ToUpper(args.Value("--order"))
		if result.Order != "ASC" && result.Order != "DESC" {
			return result, false
		}
	}
	for _, filter := range []struct {
		key     string
		allowed []string
		dst     *[]string
	}{
		{"--urgent", []string{"low", "medium", "high", "critical"}, &result.Urgents},
		{"--status", []string{"open", "accepted", "rejected"}, &result.Statuses},
	} {
		if !args.HasValue(filter.key) {
			continue
		}
		for v := range strings.SplitSeq(args.Value(filter.key), ",") {
			if !slices.Contains(filter.allowed, v) || slices.Contains(*filter.dst, v) {
				return result, false
			}
			*filter.dst = append(*filter.dst, v)
		}
	}
	if slices.Contains(result.Statuses, "open") && (len(result.Statuses) > 1 || args.Bool("--closed")) {
		return result, false
	}
	for flag, dst := range map[string]*[]string{"--label-ids": &result.LabelIDs, "--created-by-ids": &result.CreatedByIDs} {
		if !args.HasValue(flag) {
			continue
		}
		for id := range strings.SplitSeq(args.Value(flag), ",") {
			if len(*dst) >= 256 || !workChangeID.MatchString(id) || slices.Contains(*dst, id) {
				return result, false
			}
			*dst = append(*dst, id)
		}
	}
	return result, true
}
