package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const meetingChangeOptions = " --workspace <ID> --team-id <ID> [--dry-run | --confirm --idempotency-key <KEY>] [--json]"

var meetingChangeCommands = []subHelp{
	{name: "link-add", summary: "미팅에 링크를 추가합니다.", usage: "riido meeting link-add <MEETING-ID> --url URL [--name NAME] [--description TEXT]" + meetingChangeOptions},
	{name: "link-edit", summary: "미팅 링크의 주소·제목·설명을 수정합니다.", usage: "riido meeting link-edit <MEETING-ID> --link-id ID [--url URL] [--name NAME] [--description TEXT]" + meetingChangeOptions},
	{name: "link-delete", summary: "미팅에서 링크를 삭제합니다.", usage: "riido meeting link-delete <MEETING-ID> --link-id ID" + meetingChangeOptions},
	{name: "card-delete", summary: "미팅 보드 항목을 삭제합니다.", usage: "riido meeting card-delete <MEETING-ID> --card-id ID" + meetingChangeOptions},
	{name: "card-convert", summary: "안건을 프로젝트, 목표, 작업 또는 하위 작업으로 전환합니다.", usage: "riido meeting card-convert <MEETING-ID> --card-id ID --title TITLE [--component-type project|milestone|task|subtask] [--destination-team-id ID] [--parent-id ID] [--stage STAGE] [--status-id ID] [--body TEXT] [--member-ids IDS] [--end-date YYYY-MM-DD] [--backlog-section-id ID] [--team-ids IDS] [--lead-member-id ID]" + meetingChangeOptions},
}

func (c contextIO) runMeetingChange(command string, raw []string) error {
	id := contextcli.NewRequestID()
	var help subHelp
	for _, entry := range meetingChangeCommands {
		if entry.name == command {
			help = entry
			break
		}
	}
	values := []string{"--team-id", "--idempotency-key"}
	var action, targetFlag string
	switch command {
	case "link-add":
		action = "ADD_LINK"
		values = append(values, "--name", "--url", "--description")
	case "link-edit":
		action, targetFlag = "EDIT_LINK", "--link-id"
		values = append(values, "--name", "--url", "--description")
	case "link-delete":
		action, targetFlag = "DELETE_LINK", "--link-id"
	case "card-delete":
		action, targetFlag = "DELETE_CARD", "--card-id"
	case "card-convert":
		action, targetFlag = "CONVERT_CARD", "--card-id"
		values = append(values, "--title", "--component-type", "--parent-id", "--destination-team-id", "--stage", "--status-id", "--member-ids", "--end-date", "--backlog-section-id", "--team-ids", "--lead-member-id", "--body")
	}
	if targetFlag != "" {
		values = append(values, targetFlag)
	}
	args, e := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Values: values, Bools: []string{"--dry-run", "--confirm"}})
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, help.usage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "미팅 링크·보드 변경은 개인 CLI에서 지원합니다.", help.usage))
	}
	field := func(name string) *string {
		if !args.HasValue(name) {
			return nil
		}
		v := args.Value(name)
		return &v
	}
	q := userauth.MeetingChange{Action: action, TeamID: args.Value("--team-id"), WorkspaceID: args.Workspace, TargetID: args.Value(targetFlag), Key: args.Value("--idempotency-key"), URL: field("--url"), Name: field("--name"), Description: field("--description"), Title: field("--title")}
	if command == "card-convert" {
		for flag, key := range map[string]string{"--component-type": "componentType", "--parent-id": "parentId", "--destination-team-id": "destinationTeamId", "--stage": "stage", "--status-id": "statusId", "--member-ids": "memberIds", "--end-date": "endDate", "--backlog-section-id": "backlogSectionId", "--team-ids": "teamIds", "--lead-member-id": "leadMemberId", "--body": "body"} {
			if !args.HasValue(flag) {
				continue
			}
			if q.Destination == nil {
				q.Destination = map[string]any{"componentType": "task"}
			}
			v := args.Value(flag)
			if key == "endDate" {
				if day, e := time.Parse(time.DateOnly, v); e == nil {
					v = day.Format("2006-01-02T15:04:05.000Z")
				}
			}
			if key == "memberIds" || key == "teamIds" {
				ids := []string{}
				if v != "" {
					ids = strings.Split(v, ",")
				}
				q.Destination[key] = ids
			} else {
				q.Destination[key] = v
			}
		}
	}

	if len(args.Positionals) == 1 {
		q.MeetingID = args.Positionals[0]
	}
	confirm := args.Bool("--confirm")
	if !q.Valid() || confirm && (args.Bool("--dry-run") || q.Key == "") {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "미팅, 대상 ID, 변경 내용과 실행 옵션을 확인하세요.", help.usage))
	}
	if !confirm {
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"mode": "user", "completed": false, "change": q}), func(w io.Writer, _ any) {
			fmt.Fprintf(w, "미리보기 · %s\n워크스페이스 %s · 팀 %s · 미팅 %s\n", help.summary, q.WorkspaceID, q.TeamID, q.MeetingID)
			if q.TargetID != "" {
				fmt.Fprintf(w, "대상 ID %s\n", q.TargetID)
			}
			for _, flag := range []string{"--name", "--url", "--description", "--title"} {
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
	ctx, receipt := userauth.WithPlanningReceipt(ctx, q)
	saved, err := s.ChangeMeeting(ctx, q)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	kind := "link_id"
	if command == "card-delete" {
		kind = "card_id"
	}
	if command == "card-convert" {
		kind = "work_id"
	}
	data := map[string]any{"mode": "user", "completed": true, "meeting_id": q.MeetingID, "action": action, kind: saved}
	if action == "ADD_LINK" && q.URL != nil {
		data["url"] = *q.URL
	}
	if kind == "link_id" {
		data["web_link_id"] = saved
	}
	receipt.AddTo(data, q)
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, data), func(w io.Writer, _ any) {
		if command == "card-convert" {
			fmt.Fprintf(w, "미팅 %s에 새 작업 %s을 연결했습니다.\n", q.MeetingID, saved)
			return
		}
		fmt.Fprintf(w, "미팅 %s 변경 완료 · %s %s\n", q.MeetingID, command, saved)
	})
}
