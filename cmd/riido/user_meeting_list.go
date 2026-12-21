package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (c contextIO) runUserMeetingList(raw []string) error {
	requestID := contextcli.NewRequestID()
	args, cliErr := c.parseUserWorkArgs(raw, contextcli.ArgSpec{Values: []string{"--work", "--team-id", "--locator-version", "--page", "--budget", "--query", "--from", "--until", "--view"}, Bools: []string{"--calendar"}, AllowLimit: true}, true)
	if cliErr != nil {
		return c.fail(wantsJSON(raw), requestID, cliErr)
	}
	if args.Help {
		printMeetingUsage(c.stderr)
		return nil
	}
	if !args.HasValue("--work") {
		return c.readTeamMeetingList(requestID, args)
	}
	if args.Bool("--calendar") || slices.ContainsFunc([]string{"--view", "--cursor", "--page", "--budget", "--limit", "--query", "--from", "--until"}, args.HasValue) {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUnsupported, "미팅 목록은 범위·페이지 옵션을 지원하지 않습니다", "작업 ID와 팀 ID 또는 표시 키와 워크스페이스/팀 범위를 지정하세요. 직접 연결된 미팅을 서버가 최대 5개 선택합니다"))
	}
	if args.WorkURL != nil && args.WorkURL.Kind != "task" && args.WorkURL.Kind != "subtask" {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "작업 URL이 필요합니다", "프로젝트와 목표는 work get으로 조회하세요"))
	}
	work, team, cliErr := relatedWorkTarget(args, args.Value("--work"))
	if cliErr != nil {
		return c.fail(args.JSON, requestID, cliErr)
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	version, err := relatedReadVersion(ctx, session, &args, work, team)
	if err != nil {
		return c.fail(args.JSON, requestID, workReadError(args, err))
	}
	list, err := session.MeetingsForWork(ctx, work, team, args.Workspace, version)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	env := contextcli.NewEnvelope(requestID, map[string]any{"mode": "user", "live": true, "meetingList": list})
	if list.ContextStatus == "partial" || slices.ContainsFunc(list.Meetings, func(row userapi.MeetingListRow) bool { return row.Status == "partial" }) {
		env.Warnings = append(env.Warnings, contextcli.Warning{Code: "CONTEXT_INCOMPLETE", Message: "선택된 미팅 요약입니다. 원래 맥락에는 이어 읽을 내용 또는 조회하지 못한 자료가 있습니다"})
	}
	return c.succeed(args.JSON, env, func(w io.Writer, _ any) { renderUserMeetingList(w, list) })
}

func renderUserMeetingList(w io.Writer, list *userapi.MeetingList) {
	fmt.Fprintf(w, "작업 %q의 선택된 연관 미팅: %d개 (최대 %d개, 한 단계)\n", list.WorkID, len(list.Meetings), list.SelectionLimit)
	for _, meeting := range list.Meetings {
		fmt.Fprintf(w, "  - %q (id=%q, team=%q)\n", meeting.Title, meeting.ID, meeting.TeamID)
	}
	fmt.Fprintln(w, "현재 권한과 서버 선택 범위 안의 미팅 요약입니다. 전체 미팅 목록이나 본문을 조회한 결과는 아닙니다.")
}

func (c contextIO) readTeamMeetingList(id string, args contextcli.Args) error {
	q := userapi.TeamMeetingRequest{Calendar: args.Bool("--calendar"), Full: args.Value("--view") == "full", WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), Query: args.Value("--query"), Page: 1, Limit: 20}
	if args.HasValue("--from") {
		v := args.Value("--from")
		q.From = &v
	}
	if args.HasValue("--until") {
		v := args.Value("--until")
		q.Until = &v
	}
	if args.HasValue("--page") {
		q.Page, _ = strconv.Atoi(args.Value("--page"))
	}
	if args.HasValue("--limit") {
		q.Limit, _ = strconv.Atoi(args.Value("--limit"))
	}
	if !validReadView(args) || q.Calendar && args.Value("--view") == "compact" || !q.Valid() || args.HasValue("--budget") || args.HasValue("--cursor") {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "워크스페이스, 팀, 날짜와 페이지 옵션을 확인하세요.", "riido meeting list --workspace <ID> --team-id <ID> [--query <검색어>] [--from YYYY-MM-DD|RFC3339] [--until YYYY-MM-DD|RFC3339] [--view compact|full] [--calendar] [--page <N>] [--limit 1..100]"))
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	page, err := session.TeamMeetings(ctx, q)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	data := map[string]any{"mode": "user", "workspace_id": q.WorkspaceID, "team_id": q.TeamID, "page": q.Page, "meetings": page.Items, "next_page": page.NextPage}
	if q.Full || q.Calendar {
		items := make([]map[string]any, 0, len(page.Items))
		for _, m := range page.Items {
			if m.UpdatedAt != "" {
				m.Details["updatedAt"] = m.UpdatedAt
			}
			items = append(items, m.Details)
		}
		data["meetings"] = items
		data["meta"] = meetingPagination(q.Page, q.Limit, *page.Total, page.NextPage)
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, data), func(w io.Writer, _ any) {
		if len(page.Items) == 0 {
			fmt.Fprintln(w, "조건에 맞는 미팅이 없습니다.")
		}
		for _, m := range page.Items {
			when := "일정 없음"
			if m.StartTime != nil {
				when = localTime(*m.StartTime).Format("2006-01-02 15:04 MST")
			}
			fmt.Fprintf(w, "%s  %s  %s\n", oneLine(m.ID), when, oneLine(m.Title))
		}
		if page.NextPage != nil {
			fmt.Fprintf(w, "다음 페이지: --page %d\n", *page.NextPage)
		}
	})
}

func meetingPagination(page, limit, total int, next *int) map[string]any {
	var prev *int
	if page > 1 {
		p := page - 1
		prev = &p
	}
	return map[string]any{"currentPage": page, "prevPage": prev, "nextPage": next, "lastPage": (total + limit - 1) / limit, "total": total}
}
