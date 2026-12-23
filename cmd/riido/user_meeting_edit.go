package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type meetingEditCommand struct {
	subHelp
	action, flags, targetFlag, resultKey string
}

var meetingEditCommands = []meetingEditCommand{
	{subHelp{name: "create", summary: "팀 미팅을 만듭니다.", usage: "riido meeting create [--title TITLE --start RFC3339 --end RFC3339 [--description TEXT] [--location TEXT] [--online true|false] [--all-day true|false]] [--color COLOR | --palette-id ID]" + meetingChangeOptions}, "CREATE", "--title --start --end --description --location --online --all-day --color --palette-id", "", "meeting_id"},
	{subHelp{name: "edit", summary: "미팅 제목과 일정, 상세 정보를 수정합니다.", usage: "riido meeting edit <MEETING-ID> [--title TITLE] [--start RFC3339] [--end RFC3339] --expected-updated-at RFC3339 [--description TEXT] [--location TEXT] [--online true|false] [--all-day true|false] [--color COLOR | --palette-id ID] [--clear-description] [--clear-location] [--clear-color]" + meetingChangeOptions}, "RENAME", "--title --expected-updated-at --start --end --description --location --online --all-day --color --palette-id", "", "meeting_id"},
	{subHelp{name: "card-add", summary: "미팅 보드에 안건을 추가합니다.", usage: "riido meeting card-add <MEETING-ID> --body TEXT [--group-id ID] [--member-id ID] [--input-format text|markdown|html]" + meetingChangeOptions}, "ADD_CARD", "--body --group-id --member-id --input-format", "--group-id", "card_id"},
	{subHelp{name: "card-edit", summary: "미팅 안건의 내용을 수정합니다.", usage: "riido meeting card-edit <MEETING-ID> --card-id ID --body TEXT --expected-revision <수정 버전>" + meetingChangeOptions}, "EDIT_CARD", "--body --expected-revision --card-id --input-format", "--card-id", "card_id"},
	{subHelp{name: "work-link", summary: "접근 가능한 프로젝트·목표 또는 같은 팀의 작업을 미팅에 연결합니다.", usage: "riido meeting work-link <MEETING-ID> --work-id ID" + meetingChangeOptions}, "LINK_WORK", "--work-id", "--work-id", "work_id"},
	{subHelp{name: "work-unlink", summary: "미팅에서 기존 작업의 연결을 해제합니다.", usage: "riido meeting work-unlink <MEETING-ID> --work-id ID" + meetingChangeOptions}, "UNLINK_WORK", "--work-id", "--work-id", "work_id"},
}

func (c contextIO) runMeetingEdit(spec meetingEditCommand, raw []string) error {
	id := contextcli.NewRequestID()
	values := append([]string{"--team-id", "--idempotency-key"}, strings.Fields(spec.flags)...)
	bools := []string{"--dry-run", "--confirm"}
	if spec.action == "RENAME" {
		bools = append(bools, "--clear-description", "--clear-location", "--clear-color")
	}
	args, e := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Values: values, Bools: bools})
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, spec.usage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "미팅 편집은 개인 CLI에서 지원합니다.", spec.usage))
	}
	value := func(flag string) *string {
		if !args.HasValue(flag) {
			return nil
		}
		v := args.Value(flag)
		return &v
	}
	q := userauth.MeetingEdit{MemberID: value("--member-id"), InputFormat: value("--input-format"), Action: spec.action, WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), Title: args.Value("--title"), StartTime: args.Value("--start"), EndTime: args.Value("--end"), ExpectedUpdatedAt: args.Value("--expected-updated-at"), Key: args.Value("--idempotency-key"), Body: value("--body"), ExpectedRevision: value("--expected-revision")}
	q.Description, q.Location, q.Color, q.PaletteID = value("--description"), value("--location"), value("--color"), value("--palette-id")
	for flag, dest := range map[string]**bool{"--online": &q.Online, "--all-day": &q.AllDay} {
		if args.HasValue(flag) {
			v := args.Value(flag)
			if v != "true" && v != "false" {
				return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "true 또는 false를 입력하세요.", spec.usage))
			}
			b := v == "true"
			*dest = &b
		}
	}
	for flag, dest := range map[string]**bool{"--clear-description": &q.ClearDescription, "--clear-location": &q.ClearLocation, "--clear-color": &q.ClearColor} {
		if args.Bool(flag) {
			b := true
			*dest = &b
		}
	}
	if spec.targetFlag != "" {
		q.TargetID = args.Value(spec.targetFlag)
	}
	if len(args.Positionals) == 1 {
		q.MeetingID = args.Positionals[0]
	}
	confirm := args.Bool("--confirm")
	if !q.Valid() || confirm && (args.Bool("--dry-run") || q.Key == "") {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "입력값과 실행 옵션을 확인하세요.", spec.usage))
	}
	if !confirm {
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"mode": "user", "completed": false, "change": q}), func(w io.Writer, _ any) {
			fmt.Fprintf(w, "미리보기 · %s\n워크스페이스 %s · 팀 %s\n", spec.summary, q.WorkspaceID, q.TeamID)
			if q.MeetingID != "" {
				fmt.Fprintf(w, "미팅 %s\n", q.MeetingID)
			}
			for _, flag := range bools[2:] {
				if args.Bool(flag) {
					fmt.Fprintln(w, flag)
				}
			}
			for flag := range strings.FieldsSeq(spec.flags) {
				if args.HasValue(flag) {
					fmt.Fprintf(w, "%s %q\n", flag, args.Value(flag))
				}
			}
			fmt.Fprintln(w, "실행하려면 --confirm --idempotency-key <KEY>를 지정하세요.")
		})
	}
	s, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), userWriteTimeout(args, true))
	defer cancel()
	saved, err := s.EditMeeting(ctx, q)
	if err != nil {
		return c.fail(args.JSON, id, meetingEditError(args, q.Action, err))
	}
	data := map[string]any{"mode": "user", "completed": true, "action": q.Action}
	if q.MeetingID != "" {
		data["meeting_id"] = q.MeetingID
	}
	data[spec.resultKey] = saved
	addPlanningFields(data, q)
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, data), func(w io.Writer, _ any) { fmt.Fprintf(w, "미팅 변경 완료 · %s %s\n", spec.resultKey, saved) })
}

func meetingHelpCommands() []subHelp {
	commands := append([]subHelp(nil), meetingChangeCommands...)
	for _, entry := range meetingEditCommands {
		commands = append(commands, entry.subHelp)
	}
	return commands
}

func meetingEditError(args contextcli.Args, action string, err error) *contextcli.CLIError {
	var apiErr *userauth.Error
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case "WORK_CHANGE_CONFLICT":
			next := "미팅 목록과 기존 요청 키를 확인하고 변경 내용을 검토하세요."
			switch action {
			case "RENAME":
				next = "riido meeting get <미팅-ID> --team-id <팀-ID> --json으로 제목과 data.meeting.details.updatedAt을 다시 읽고 변경 내용과 요청 키를 확인하세요."
			case "EDIT_CARD":
				next = "riido meeting cards <미팅-ID> --workspace <워크스페이스-ID> --team-id <팀-ID> --json으로 안건의 수정 버전과 내용을 다시 확인하세요."
			}
			return contextcli.Fail(contextcli.CodeConflict, "미팅이 변경됐거나 요청 키가 다른 내용에 사용됐습니다.", next)
		case "WORK_CHANGE_DENIED":
			return contextcli.Fail(contextcli.CodePermissionDenied, "미팅 변경 요청이 거절되었습니다.", "팀과 미팅 ID, 계정의 접근 권한을 확인하세요.")
		case "WORK_CHANGE_INVALID":
			return contextcli.Fail(contextcli.CodeUsage, "미팅 변경 요청이 올바르지 않습니다.", "입력한 미팅 정보와 변경 대상을 확인하세요.")
		case "WORK_CHANGE_UNCONFIRMED":
			return unconfirmedChange("미팅 저장 결과를 확인할 수 없습니다.", "미팅 목록이나 상세에서 저장 여부를 확인하세요. 재시도할 때는 같은 입력과 요청 키를 사용하세요.")
		}
	}
	return userAuthErrorFor(args, err)
}
