package main

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const meetingLinksUsage = "riido meeting links <MEETING-ID> --workspace <ID> --team-id <ID> [--link-id ID | --page N --limit 1..100] [--json]"

const meetingCardsUsage = "riido meeting cards <MEETING-ID> --workspace <ID> --team-id <ID> [--page N] [--limit 1..100] [--json]"

func (c contextIO) runMeetingPage(command string, raw []string) error {
	usage := meetingLinksUsage
	if command == "cards" {
		usage = meetingCardsUsage
	}
	id := contextcli.NewRequestID()
	spec := contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Values: []string{"--team-id", "--page"}, AllowLimit: true}
	if command == "links" {
		spec.Values = append(spec.Values, "--link-id")
	}
	args, e := c.parseArgs(raw, spec)
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, usage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "미팅 목록 조회는 개인 CLI에서 지원합니다", usage))
	}
	if args.HasValue("--link-id") && (!userapi.ValidThreadReadID(args.Value("--link-id")) || args.HasValue("--page") || args.HasValue("--limit")) {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "링크 ID와 페이지 옵션을 확인하세요", usage))
	}
	q := userapi.MeetingPageRequest{WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), Page: 1, Limit: 20}
	if len(args.Positionals) == 1 {
		q.MeetingID = args.Positionals[0]
	}
	if args.HasValue("--page") {
		q.Page, _ = strconv.Atoi(args.Value("--page"))
	}
	if args.HasValue("--limit") {
		q.Limit, _ = strconv.Atoi(args.Value("--limit"))
	}
	if !q.Valid() {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "미팅·팀·워크스페이스와 페이지 범위를 확인하세요", usage))
	}
	s, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	if command == "cards" {
		page, err := s.MeetingCards(ctx, q)
		if err != nil {
			return c.fail(args.JSON, id, userAuthErrorFor(args, err))
		}
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"mode": "user", "workspace_id": q.WorkspaceID, "team_id": q.TeamID, "meeting_id": q.MeetingID, "page": q.Page, "cards": page.Items, "next_page": page.NextPage}), func(w io.Writer, _ any) {
			if len(page.Items) == 0 {
				fmt.Fprintln(w, "이 페이지에 미팅 안건이 없습니다.")
			}
			for _, card := range page.Items {
				fmt.Fprintf(w, "%s  %s\n  그룹 %s · 수정 버전 %s\n", oneLine(card.ID), oneLine(card.Preview), oneLine(card.GroupID), card.Revision)
				if card.Converted {
					fmt.Fprintln(w, "  작업으로 전환됨")
				}
			}
			if page.NextPage != nil {
				fmt.Fprintf(w, "다음 페이지: --page %d\n", *page.NextPage)
			}
		})
	}
	if target := args.Value("--link-id"); target != "" {
		q.Limit = 100
		for {
			page, err := s.MeetingLinks(ctx, q)
			if err != nil {
				return c.fail(args.JSON, id, userAuthErrorFor(args, err))
			}
			for _, link := range page.Items {
				if link.ID == target {
					return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"mode": "user", "workspace_id": q.WorkspaceID, "team_id": q.TeamID, "meeting_id": q.MeetingID, "link": link}), func(w io.Writer, _ any) {
						fmt.Fprintf(w, "%s  %s  %s\n%s\n", oneLine(link.ID), oneLine(link.Name), oneLine(link.URL), oneLine(link.Description))
					})
				}
			}
			if page.NextPage == nil {
				return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeNotFound, "이 미팅에서 해당 링크를 찾을 수 없습니다", "미팅 ID와 링크 ID를 확인하세요"))
			}
			q.Page = *page.NextPage
		}
	}
	page, err := s.MeetingLinks(ctx, q)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"mode": "user", "workspace_id": q.WorkspaceID, "team_id": q.TeamID, "meeting_id": q.MeetingID, "page": q.Page, "links": page.Items, "next_page": page.NextPage}), func(w io.Writer, _ any) {
		if len(page.Items) == 0 {
			fmt.Fprintln(w, "이 페이지에 미팅 링크가 없습니다.")
		}
		for _, l := range page.Items {
			fmt.Fprintf(w, "%s  %s  %s\n", oneLine(l.ID), oneLine(l.Name), oneLine(l.URL))
		}
		if page.NextPage != nil {
			fmt.Fprintf(w, "다음 페이지: --page %d\n", *page.NextPage)
		}
	})
}
