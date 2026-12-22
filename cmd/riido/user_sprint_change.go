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

type sprintCommand struct {
	name, summary, args string
	fields              []string
}

var sprintWrites = []sprintCommand{
	{"create", "팀의 반복 일정 다음에 스프린트 한 건을 추가합니다.", "--title <제목> [--description <설명>]", []string{"--title", "--description"}},
	{"update", "스프린트 제목 또는 설명을 수정합니다.", "<ID> [--title <제목>] [--description <설명>]", []string{"--title", "--description"}},
	{"delete", "예정된 스프린트 한 건을 삭제합니다.", "<ID>", nil},
	{"add-work", "작업을 스프린트에 편입합니다.", "<ID> --work-id <작업-ID>", []string{"--work-id"}},
	{"remove-work", "작업을 스프린트에서 제외합니다.", "<ID> --work-id <작업-ID>", []string{"--work-id"}},
}

func (cmd sprintCommand) usage() string {
	return "riido sprint " + cmd.name + " " + cmd.args + " --workspace <ID> --team-id <ID> [--dry-run] [--idempotency-key <KEY>] [--json]"
}

func sprintHelp() []subHelp {
	entries := []subHelp{{name: "current", summary: "진행 중인 스프린트를 봅니다.", usage: sprintCurrentUsage}, {name: "list", summary: "페이지별 스프린트 목록을 봅니다.", usage: sprintListUsage}, {name: "get", summary: "스프린트 설명과 작업 수를 봅니다.", usage: sprintGetUsage}}
	for _, cmd := range sprintWrites {
		entries = append(entries, subHelp{name: cmd.name, summary: cmd.summary, usage: cmd.usage()})
	}
	return entries
}

func (cmd sprintCommand) run(c contextIO, raw []string) error {
	id := contextcli.NewRequestID()
	bools := []string{"--dry-run"}
	fields := append([]string{"--team-id", "--idempotency-key"}, cmd.fields...)
	args, e := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Values: fields, Bools: bools})
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	usage := cmd.usage()
	if args.Help {
		fmt.Fprintln(c.stderr, usage)
		return nil
	}
	fail := func(s string) error { return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, s, usage)) }
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "스프린트 변경은 개인 CLI에서 사용할 수 있습니다", usage))
	}
	ch := userauth.SprintChange{Action: strings.ToUpper(strings.ReplaceAll(cmd.name, "-", "_")), WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), Key: id}
	if !workChangeID.MatchString(ch.WorkspaceID) || !workChangeID.MatchString(ch.TeamID) {
		return fail("워크스페이스와 팀 ID를 확인하세요")
	}
	if cmd.name == "create" {
		if len(args.Positionals) != 0 {
			return fail("새 스프린트는 ID 없이 추가하세요")
		}
	} else {
		if len(args.Positionals) != 1 || !workChangeID.MatchString(args.Positionals[0]) {
			return fail("스프린트 ID를 확인하세요")
		}
		ch.SprintID = args.Positionals[0]
	}
	if args.HasValue("--title") {
		v := args.Value("--title")
		if strings.TrimSpace(v) == "" || len(v) > 4096 {
			return fail("제목을 확인하세요")
		}
		ch.Title = &v
	}
	if args.HasValue("--description") {
		v := args.Value("--description")
		if len(v) > 16384 {
			return fail("설명은 16384바이트까지 입력하세요")
		}
		ch.Description = &v
	}
	switch cmd.name {
	case "create":
		if ch.Title == nil {
			return fail("제목을 지정하세요")
		}
	case "update":
		if ch.Title == nil && ch.Description == nil {
			return fail("새 제목 또는 설명을 지정하세요")
		}
	case "add-work", "remove-work":
		ch.WorkID = args.Value("--work-id")
		if !workChangeID.MatchString(ch.WorkID) {
			return fail("작업 ID를 지정하세요")
		}
	}
	if args.HasValue("--idempotency-key") {
		ch.Key = args.Value("--idempotency-key")
		if !workRequestKey.MatchString(ch.Key) {
			return fail("중복 방지 키를 확인하세요")
		}
	}
	if args.Bool("--dry-run") && cmd.name == "create" {
		session, err := c.openUserSession(args)
		if err != nil {
			return c.fail(args.JSON, id, userAuthErrorFor(args, err))
		}
		ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
		defer cancel()
		plan, err := session.PreviewSprint(ctx, ch.WorkspaceID, ch.TeamID)
		if err != nil {
			return c.fail(args.JSON, id, userAuthErrorFor(args, err))
		}
		if !plan.Scheduled {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeConflict, "진행 중인 반복 일정이 없습니다", "팀에서 스프린트 반복 일정을 시작한 뒤 다시 미리보기 하세요"))
		}
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"dryRun": true, "change": ch, "schedule": plan}), func(w io.Writer, _ any) {
			fmt.Fprintf(w, "반복 일정 기준 예상 기간 (UTC) · %s ~ %s (종료 시각 제외)\n", *plan.StartDate, *plan.EndDate)
		})
	}
	if args.Bool("--dry-run") {
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"dryRun": true, "change": ch}), func(w io.Writer, _ any) {
			fmt.Fprintf(w, "미리보기 · %s · 워크스페이스 %s · 팀 %s · %s %s\n", cmd.summary, ch.WorkspaceID, ch.TeamID, cliui.Safe(ch.SprintID), cliui.Safe(ch.WorkID))
		})
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	timeout := args.Timeout
	if !args.HasValue("--timeout") {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	saved, err := session.ChangeSprint(ctx, ch)
	if err != nil {
		var e *userauth.Error
		if errors.As(err, &e) {
			switch e.Code {
			case "WORK_CHANGE_DENIED":
				return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodePermissionDenied, "스프린트 관리 권한이 없습니다", usage))
			case "WORK_CHANGE_CONFLICT":
				return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeConflict, "스프린트 일정 상태 또는 중복 방지 키를 확인하세요", "팀의 반복 일정과 현재 스프린트 상태를 확인하세요"))
			case "WORK_CHANGE_INVALID":
				return fail("입력 및 현재 스프린트 상태를 확인하세요")
			case "WORK_CHANGE_UNCONFIRMED":
				return c.fail(args.JSON, id, unconfirmedChange("스프린트 저장 결과를 확인할 수 없습니다", "먼저 변경 결과를 조회하세요. 재시도할 때는 같은 입력과 --idempotency-key "+ch.Key+"를 사용하세요"))
			}
		}
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]string{"id": saved, "idempotencyKey": ch.Key}), func(w io.Writer, _ any) { fmt.Fprintln(w, cliui.Safe(saved)) })
}
