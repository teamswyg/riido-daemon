package main

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const meetingTemplatesUsage = "riido meeting templates --workspace <ID> --team-id <ID> [--query TEXT] [--view compact|full] [--page N] [--limit 1..100] [--json]"

func (c contextIO) runMeetingTemplates(raw []string) error {
	id := contextcli.NewRequestID()
	args, e := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 0, Values: []string{"--team-id", "--page", "--query", "--view"}, AllowLimit: true})
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, meetingTemplatesUsage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "미팅 템플릿 조회는 개인 CLI에서 지원합니다", meetingTemplatesUsage))
	}
	q := userapi.MeetingTemplatesRequest{Full: args.Value("--view") == "full", WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), Page: 1, Limit: 20}
	q.Query = args.Value("--query")
	if args.HasValue("--page") {
		q.Page, _ = strconv.Atoi(args.Value("--page"))
	}
	if args.HasValue("--limit") {
		q.Limit, _ = strconv.Atoi(args.Value("--limit"))
	}
	if !validReadView(args) || !q.Valid() {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "팀·워크스페이스와 페이지 범위를 확인하세요", meetingTemplatesUsage))
	}
	s, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	page, err := s.MeetingTemplates(ctx, q)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	data := map[string]any{"mode": "user", "workspace_id": q.WorkspaceID, "team_id": q.TeamID, "page": q.Page, "templates": page.Items, "next_page": page.NextPage}
	if q.Full {
		data["meta"] = meetingPagination(q.Page, q.Limit, *page.Total, page.NextPage)
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, data), func(w io.Writer, _ any) {
		if len(page.Items) == 0 {
			fmt.Fprintln(w, "이 페이지에 미팅 템플릿가 없습니다.")
		}
		for _, item := range page.Items {
			fmt.Fprintf(w, "%s  %s", oneLine(item.ID), oneLine(item.Title))
			if item.RepeatType != nil {
				fmt.Fprintf(w, "  반복 %s", oneLine(*item.RepeatType))
				if item.Timezone != nil {
					fmt.Fprintf(w, "  %s", oneLine(*item.Timezone))
				}
				if item.NextOccurrence != nil {
					fmt.Fprintf(w, "  다음 %s", localStamp(*item.NextOccurrence))
				} else {
					fmt.Fprint(w, "  다음 일정 확인 불가")
				}
			} else {
				fmt.Fprint(w, "  반복 없음")
			}
			fmt.Fprintf(w, "  수정 시각 %s\n", localStamp(item.UpdatedAt))
		}
		if page.NextPage != nil {
			fmt.Fprintf(w, "다음 페이지: --page %d\n", *page.NextPage)
		}
	})
}
