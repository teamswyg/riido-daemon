package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (c contextIO) runUserWorkList(sub workCommand, raw []string) error {
	requestID := contextcli.NewRequestID()
	args, cliErr := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, AllowLimit: true, Bools: []string{"--archived"}, Values: []string{"--sprint-id", "--query", "--team-id", "--member-id", "--status-id", "--label-id", "--project-id", "--start-from", "--start-through", "--due-from", "--due-through", "--sort", "--timezone"}})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), requestID, cliErr)
	}
	if args.Help {
		printWorkUsage(c.stderr)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUnsupported, "사용자 모드에서 팀 작업 목록을 볼 수 있습니다", "사용자 터미널에서 실행하세요"))
	}
	q := userapi.TeamWorkListRequest{SprintID: args.Value("--sprint-id"), Archived: args.Bool("--archived"), Query: strings.TrimSpace(args.Value("--query")), WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), Mine: sub == workCommandMine, MemberID: args.Value("--member-id"), StatusID: args.Value("--status-id"), LabelID: args.Value("--label-id"), Limit: 20, Cursor: args.Cursor, ProjectID: args.Value("--project-id"), Sort: args.Value("--sort")}
	if args.HasValue("--limit") {
		q.Limit, _ = strconv.Atoi(args.Value("--limit"))
		if strconv.Itoa(q.Limit) != args.Value("--limit") {
			q.Limit = 0
		}
	}
	for _, flag := range []string{"--sprint-id", "--query", "--member-id", "--label-id", "--status-id", "--cursor", "--project-id", "--sort"} {
		if args.HasValue(flag) && args.Value(flag) == "" {
			return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "빈 옵션 값을 사용할 수 없습니다", flag+" 옵션을 확인하세요"))
		}
	}
	location, err := parseWorkListDates(args, &q)
	if err != nil {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, err.Error(), "riido work "+string(sub)+" --help"))
	}
	if !q.Valid() {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "워크스페이스와 팀 ID, 필터 또는 페이지 값을 확인하세요", "riido work "+string(sub)+" --help"))
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	page, err := session.TeamWorkList(ctx, q)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(requestID, map[string]any{"mode": "user", "workList": page}), func(w io.Writer, _ any) {
		for _, item := range page.Items {
			key := item.Key
			if key == "" {
				key = item.ID
			}
			fmt.Fprintf(w, "%s  %s", cliui.Safe(key), cliui.Safe(item.Title))
			if q.StartFrom != "" || q.StartBefore != "" || q.Sort == "start-asc" || q.Sort == "start-desc" {
				printWorkListDate(w, "시작", item.StartDate, location)
			}
			if q.DueFrom != "" || q.DueBefore != "" || q.Sort == "due-asc" || q.Sort == "due-desc" {
				printWorkListDate(w, "마감", item.EndDate, location)
			}
			fmt.Fprintln(w)
		}
		if len(page.Items) == 0 {
			fmt.Fprintln(w, "조건에 맞는 작업이 없습니다.")
		}
		if page.NextCursor != nil {
			fmt.Fprintf(w, "다음 페이지: --cursor %s\n", *page.NextCursor)
		}
	})
}

func printWorkListDate(w io.Writer, label string, stamp *time.Time, location *time.Location) {
	value := "없음"
	if stamp != nil {
		value = stamp.In(location).Format(time.DateOnly)
	}
	fmt.Fprintf(w, "  %s %s", label, value)
}

func parseWorkListDates(args contextcli.Args, q *userapi.TeamWorkListRequest) (*time.Location, error) {
	name := "Local"
	if args.HasValue("--timezone") {
		name = args.Value("--timezone")
	}
	location, err := time.LoadLocation(name)
	if name == "" || err != nil {
		return nil, fmt.Errorf("--timezone에 Asia/Seoul 같은 시간대 이름을 지정하세요")
	}
	hasDate := false
	for _, field := range []struct {
		flag    string
		target  *string
		through bool
	}{
		{"--start-from", &q.StartFrom, false},
		{"--start-through", &q.StartBefore, true},
		{"--due-from", &q.DueFrom, false},
		{"--due-through", &q.DueBefore, true},
	} {
		if !args.HasValue(field.flag) {
			continue
		}
		hasDate = true
		value := args.Value(field.flag)
		start, err := workDayStart(value, location)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", field.flag, err)
		}
		if field.through {
			// Use the next existing civil day, including midnight offset changes and skipped dates.
			day, _ := time.Parse(time.DateOnly, value)
			for {
				day = day.AddDate(0, 0, 1)
				if day.Year() > 9999 {
					return nil, fmt.Errorf("%s의 다음 날짜가 지원 범위를 벗어납니다", field.flag)
				}
				start, err = workDayStart(day.Format(time.DateOnly), location)
				if err == nil {
					break
				}
			}
		}
		*field.target = start.UTC().Format(time.RFC3339)
	}
	if !hasDate && (q.Sort == "" || q.Sort == "id") && args.HasValue("--timezone") {
		return nil, fmt.Errorf("--timezone은 날짜 필터 또는 날짜 정렬과 함께 사용하세요")
	}
	return location, nil
}
