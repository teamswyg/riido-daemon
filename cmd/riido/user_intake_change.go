package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type intakeCommand struct {
	name, summary, arguments string
	flags                    []string
}

var intakeWrites = []intakeCommand{
	{"create", "새 대기 요청을 접수합니다.", "--title <제목> [--content <Markdown 본문>] [--urgent low|medium|high|critical] [--label-ids <IDs>] [--attributes JSON]", []string{"--title", "--content", "--urgent", "--label-ids", "--attributes"}},
	{"update", "열린 대기 요청의 속성을 수정합니다.", "<ID> [--title <제목>] [--attributes JSON]", []string{"--title", "--attributes"}},
	{"review-unlink", "현재 검토 연결을 해제합니다.", "<ID> --review-id <UUID>", []string{"--review-id"}},
	{"approve", "요청을 승인하고 연결된 작업 또는 백로그 ID를 반환합니다.", "<ID> --to task|backlog [--status-id <ID>] [--section-id <ID>] [--attributes JSON]", []string{"--to", "--status-id", "--section-id", "--attributes"}},
	{"reject", "요청을 거절합니다.", "<ID> [--reason <사유>]", []string{"--reason"}},
	{"cancel", "요청을 취소합니다.", "<ID> [--reason <사유>]", []string{"--reason"}},
	{"restore", "거절하거나 취소한 요청을 대기함으로 돌립니다.", "<ID>", nil},
	{"delete", "대기 요청을 휴지통으로 옮깁니다.", "<ID>", nil},
}

func (cmd intakeCommand) usage() string {
	return "riido intake " + cmd.name + " " + cmd.arguments + " --workspace <ID> --team-id <ID> [--dry-run] [--idempotency-key <KEY>] [--json]"
}

func (cmd intakeCommand) run(c contextIO, raw []string) error {
	id := contextcli.NewRequestID()
	fields := append([]string{"--team-id", "--idempotency-key"}, cmd.flags...)
	args, e := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Values: fields, Bools: []string{"--dry-run"}})
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	usage := cmd.usage()
	if args.Help {
		fmt.Fprintln(c.stderr, usage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "대기함 변경은 개인 CLI에서 사용할 수 있습니다", usage))
	}
	invalid := func(s string) error { return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, s, usage)) }
	change := userauth.IntakeChange{Action: strings.ToUpper(cmd.name), WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), Key: id}
	if !workChangeID.MatchString(change.WorkspaceID) || !workChangeID.MatchString(change.TeamID) {
		return invalid("워크스페이스와 팀 ID를 확인하세요")
	}
	if cmd.name == "create" {
		filters, ok := intakeFilters(args)
		if !ok {
			return invalid("긴급도와 쉼표로 구분한 라벨 ID를 확인하세요")
		}
		change.Urgent = args.Value("--urgent")
		change.LabelIDs = filters.LabelIDs
		if len(args.Positionals) != 0 {
			return invalid("새 대기 요청은 ID 없이 접수하세요")
		}
	} else {
		if len(args.Positionals) != 1 || !workChangeID.MatchString(args.Positionals[0]) {
			return invalid("대기 요청 ID를 지정하세요")
		}
		change.IntakeID = args.Positionals[0]
	}
	if args.HasValue("--attributes") {
		v, ok := userauth.ParseCLIAttributes("intake."+cmd.name, args.Value("--attributes"))
		if !ok {
			return invalid("대기 속성과 JSON 형식을 확인하세요")
		}
		change.Attributes = v
	}
	if cmd.name == "review-unlink" {
		change.Action = "REVIEW_UNLINK"
		change.ReviewID = args.Value("--review-id")
		if len(change.ReviewID) != 36 || !workChangeID.MatchString(change.ReviewID) {
			return invalid("검토 ID를 확인하세요")
		}
	}
	if cmd.name == "create" || cmd.name == "update" && (args.HasValue("--title") || change.Attributes == nil) {
		title := args.Value("--title")
		if strings.TrimSpace(title) == "" || len(title) > userauth.MaxChangeBytes {
			return invalid("제목을 확인하세요")
		}
		change.Title = &title
	}
	if args.HasValue("--content") {
		v := args.Value("--content")
		if len(v) > userauth.MaxChangeBytes {
			return invalid("본문은 25 MiB까지 입력하세요")
		}
		change.Content = &v
	}
	if args.HasValue("--reason") {
		v := args.Value("--reason")
		if len(v) > userauth.MaxChangeBytes {
			return invalid("사유는 25 MiB까지 입력하세요")
		}
		change.Reason = &v
	}
	if cmd.name == "approve" {
		change.Destination = args.Value("--to")
		switch change.Destination {
		case "task":
			if args.HasValue("--section-id") {
				return invalid("작업으로 승인할 때는 섹션을 지정할 수 없습니다")
			}
			if args.HasValue("--status-id") {
				change.StatusID = args.Value("--status-id")
				if !workChangeID.MatchString(change.StatusID) {
					return invalid("작업 상태 ID를 확인하세요")
				}
			}
		case "backlog":
			change.BacklogSectionID = args.Value("--section-id")
			if args.HasValue("--status-id") || args.HasValue("--section-id") && !workChangeID.MatchString(change.BacklogSectionID) {
				return invalid("백로그로 승인할 때는 --status-id를 빼고 섹션을 지정하려면 유효한 --section-id를 입력하세요")
			}
		default:
			return invalid("--to로 task 또는 backlog를 지정하세요")
		}
	}
	if args.HasValue("--idempotency-key") {
		change.Key = args.Value("--idempotency-key")
		if !workRequestKey.MatchString(change.Key) {
			return invalid("중복 방지 키를 확인하세요")
		}
	}
	if args.Bool("--dry-run") {
		return c.succeed(args.JSON, intakeChangeEnvelope(id, cmd.name, map[string]any{"dryRun": true, "change": change}), func(w io.Writer, _ any) {
			if change.Attributes != nil || change.ReviewID != "" {
				fmt.Fprintf(w, "%q %q\n", change.ReviewID, fmt.Sprint(change.Attributes))
			}
			fmt.Fprintf(w, "미리보기 · %s · 워크스페이스 %s · 팀 %s · %s %s\n", cmd.summary, change.WorkspaceID, change.TeamID, cliui.Safe(change.IntakeID), cliui.Safe(change.Destination))
		})
	}
	service, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	timeout := args.Timeout
	if !args.HasValue("--timeout") {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ctx, receipt := userauth.WithPlanningReceipt(ctx, change)
	saved, err := service.ChangeIntake(ctx, change)
	if err != nil {
		var e *userauth.Error
		if errors.As(err, &e) {
			switch e.Code {
			case "WORK_CHANGE_CONFLICT":
				return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeConflict, "요청이 이미 변경됐거나 사용된 중복 방지 키입니다", "현재 요청 상태와 입력을 확인하세요"))
			case "WORK_CHANGE_DENIED":
				return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodePermissionDenied, "해당 팀의 대기 요청을 변경할 권한이 없습니다", usage))
			case "WORK_CHANGE_INVALID":
				return invalid("요청 상태와 입력값을 확인하세요")
			case "WORK_CHANGE_UNCONFIRMED":
				return c.fail(args.JSON, id, unconfirmedChange("대기함 저장 결과를 확인할 수 없습니다", "먼저 변경 결과를 조회하세요. 재시도할 때는 같은 입력과 --idempotency-key "+change.Key+"를 사용하세요"))
			}
		}
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	kind := change.Destination
	if kind == "" {
		kind = "intake"
	}
	result := map[string]any{"id": saved, "kind": kind, "idempotencyKey": change.Key}
	if action, ok := map[string]string{"cancel": "cancel", "restore": "revert_cancel", "reject": "reject"}[cmd.name]; ok {
		result["action"], result["intake_id"], result["team_id"] = action, saved, change.TeamID
	}
	addPlanningFields(result, change)
	receipt.AddTo(result, change)
	return c.succeed(args.JSON, intakeChangeEnvelope(id, cmd.name, result), func(w io.Writer, _ any) { fmt.Fprintf(w, "%s  %s\n", kind, cliui.Safe(saved)) })
}

func intakeChangeEnvelope(id, action string, data any) contextcli.Envelope {
	env := contextcli.NewEnvelope(id, data)
	if action == "cancel" || action == "reject" {
		env.Warnings = append(env.Warnings, contextcli.Warning{
			Code: "INTAKE_CLOSED_STATUS", Message: "취소와 거절은 모두 rejected로 저장됩니다. intake list --closed --status rejected로 확인하세요.",
		})
	}
	return env
}

func intakeWriteHelp() []subHelp {
	var entries []subHelp
	for _, cmd := range intakeWrites {
		entries = append(entries, subHelp{name: cmd.name, summary: cmd.summary, usage: cmd.usage()})
	}
	return entries
}
