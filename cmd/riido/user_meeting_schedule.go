package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const (
	meetingScheduleArgs    = " <TEMPLATE-ID> --workspace <ID> --team-id <ID> --start YYYY-MM-DD --expected-updated-at <RFC3339>"
	meetingScheduleConfirm = " [--dry-run | --confirm --idempotency-key <KEY>] [--json]"
	meetingOnceUsage       = "riido meeting from-template" + meetingScheduleArgs + meetingScheduleConfirm + " (UTC)"
	meetingRepeatUsage     = "riido meeting repeat" + meetingScheduleArgs + " --frequency daily|weekly|monthly --timezone <IANA> [--days mon,wed]" + meetingScheduleConfirm
)

func (c contextIO) runMeetingSchedule(command string, raw []string) error {
	id := contextcli.NewRequestID()
	usage := meetingOnceUsage
	vals := []string{"--team-id", "--start", "--expected-updated-at", "--idempotency-key"}
	if command == "repeat" {
		usage = meetingRepeatUsage
		vals = append(vals, "--frequency", "--timezone", "--days")
	}
	args, e := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Values: vals, Bools: []string{"--dry-run", "--confirm"}})
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, usage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "미팅 생성과 반복 일정 설정은 개인 CLI에서 지원합니다.", usage))
	}
	q := userauth.MeetingSchedule{WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), Action: "CREATE_ONCE", Timezone: "UTC", DayOfWeek: []string{}, StartDate: args.Value("--start"), ExpectedUpdatedAt: args.Value("--expected-updated-at"), Key: args.Value("--idempotency-key")}
	if len(args.Positionals) == 1 {
		q.TemplateID = args.Positionals[0]
	}
	if command == "repeat" {
		q.Action = "SET_REPEAT"
		q.Timezone = args.Value("--timezone")
		q.RepeatType = args.Value("--frequency")
		if args.HasValue("--days") {
			days := map[string]string{"sun": "0", "mon": "1", "tue": "2", "wed": "3", "thu": "4", "fri": "5", "sat": "6"}
			for day := range strings.SplitSeq(args.Value("--days"), ",") {
				q.DayOfWeek = append(q.DayOfWeek, days[strings.ToLower(strings.TrimSpace(day))])
			}
		}
	}
	confirm := args.Bool("--confirm")
	if !q.Valid() || confirm && (q.Key == "" || args.Bool("--dry-run")) {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "템플릿 ID, 수정 시각, 시작일과 일정 옵션을 확인하세요. 주간 반복에는 --days mon,wed 형식으로 요일을 지정하세요.", usage))
	}
	if !confirm {
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"mode": "user", "completed": false, "schedule": q}), func(w io.Writer, _ any) {
			fmt.Fprintf(w, "미리보기 · 워크스페이스 %s · 팀 %s · 템플릿 %s\n", q.WorkspaceID, q.TeamID, q.TemplateID)
			if command == "repeat" {
				fmt.Fprintf(w, "팀 반복 일정을 설정합니다. 기존 반복 일정이 있으면 변경됩니다.\n시작일 %s · 시간대 %s · 주기 %s", q.StartDate, oneLine(q.Timezone), q.RepeatType)
				if len(q.DayOfWeek) > 0 {
					fmt.Fprintf(w, " · 요일 %s", oneLine(args.Value("--days")))
				}
				fmt.Fprintln(w)
			} else {
				fmt.Fprintf(w, "미팅 한 건을 만듭니다. 날짜 %s · 시간대 UTC\n", q.StartDate)
			}
			fmt.Fprintln(w, "실행하려면 --confirm --idempotency-key <KEY>를 지정하세요.")
		})
	}
	svc, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), userWriteTimeout(args, true))
	defer cancel()
	saved, err := svc.ScheduleMeeting(ctx, q)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	result := map[string]any{"mode": "user", "completed": true, "template_id": q.TemplateID, "start_date": q.StartDate, "timezone": q.Timezone, "action": q.Action}
	if command == "from-template" {
		result["meeting_id"] = saved
	} else {
		result["frequency"] = q.RepeatType
		result["days"] = q.DayOfWeek
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, result), func(w io.Writer, _ any) {
		if command == "repeat" {
			fmt.Fprintf(w, "템플릿 %s의 팀 반복 일정을 설정했습니다. %s · %s\n", saved, q.RepeatType, oneLine(q.Timezone))
			return
		}
		fmt.Fprintf(w, "미팅 %s을 만들었습니다. 템플릿 %s · %s UTC\n", saved, q.TemplateID, q.StartDate)
	})
}
