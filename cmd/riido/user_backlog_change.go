package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type backlogCommand struct {
	name, summary, args string
	fields              []string
}

var workConvert = backlogCommand{"convert-work", "작업을 백로그 또는 대기로 옮깁니다.", "<ID> --to backlog|intake [--section-id <ID>]", []string{"--to", "--section-id"}}

var backlogWrites = []backlogCommand{
	{"convert", "백로그를 같은 ID의 작업으로 전환합니다.", "<ID> [--attributes JSON]", []string{"--attributes"}},
	{"create", "백로그 항목을 추가합니다.", "[--section-id <ID>] --title <제목> [--attributes JSON]", []string{"--section-id", "--title", "--attributes"}},
	{"update", "제목을 수정하거나 다른 섹션으로 옮깁니다.", "<ID> [--title <제목>] [--section-id <ID>] [--attributes JSON] 또는 --label-ids <IDs> 또는 [--add-label-ids <IDs>] [--remove-label-ids <IDs>]", []string{"--title", "--section-id", "--label-ids", "--add-label-ids", "--remove-label-ids", "--attributes"}},
	{"cancel", "백로그 항목을 취소합니다.", "<ID> [--reason <사유>]", []string{"--reason"}},
	{"restore", "취소한 항목을 복구합니다.", "<ID>", nil},
	{"delete", "항목을 휴지통으로 옮깁니다.", "<ID>", nil},
	{"section-create", "섹션을 만듭니다.", "--name <이름>", []string{"--name"}},
	{"section-rename", "섹션 이름을 바꿉니다.", "<섹션-ID> --name <이름> [--position N]", []string{"--name", "--position"}},
	{"section-move", "섹션 순서를 바꿉니다. 첫 위치는 1입니다.", "<섹션-ID> --position <순서>", []string{"--position"}},
	{"section-delete", "섹션을 삭제합니다. 항목을 함께 휴지통으로 옮기려면 --include-items를 지정하세요.", "<섹션-ID> [--include-items]", nil},
}

func (cmd backlogCommand) usage() string {
	name := "riido backlog " + cmd.name
	if cmd.name == "convert-work" {
		name = "riido work convert"
	}
	return name + " " + cmd.args + " --workspace <ID> --team-id <ID> [--dry-run] [--idempotency-key <KEY>] [--json]"
}

func backlogHelp() []subHelp {
	entries := []subHelp{{"sections", "팀의 활성 섹션과 ID를 순서대로 봅니다.", backlogSectionsUsage, nil, "riido backlog sections --team-id <TEAM-ID>"}}
	entries = append(entries, subHelp{name: "list", summary: "선택한 섹션의 진행 전 백로그를 순서대로 봅니다.", usage: backlogListUsage})
	for _, cmd := range backlogWrites {
		entries = append(entries, subHelp{name: cmd.name, summary: cmd.summary, usage: cmd.usage()})
	}
	return entries
}

func (cmd backlogCommand) run(c contextIO, raw []string) error {
	id := contextcli.NewRequestID()
	bools := []string{"--dry-run"}
	if cmd.name == "section-delete" {
		bools = append(bools, "--include-items")
	}
	fields := append([]string{"--team-id", "--idempotency-key"}, cmd.fields...)
	args, e := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, AllowHyphenID: cmd.name == "convert", Values: fields, Bools: bools})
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
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "백로그 변경은 개인 CLI에서 사용할 수 있습니다", usage))
	}
	ch := userauth.BacklogChange{Action: strings.ToUpper(strings.ReplaceAll(cmd.name, "-", "_")), WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), Key: id, IncludeItems: args.Bool("--include-items")}
	if !workChangeID.MatchString(ch.WorkspaceID) || !workChangeID.MatchString(ch.TeamID) {
		return fail("워크스페이스와 팀 ID를 확인하세요")
	}
	if cmd.name == "create" || cmd.name == "section-create" {
		if len(args.Positionals) > 0 {
			return fail("새 항목은 ID 없이 추가하세요")
		}
	} else {
		if len(args.Positionals) != 1 || !workChangeID.MatchString(args.Positionals[0]) {
			return fail("대상 ID를 확인하세요")
		}
		if strings.HasPrefix(cmd.name, "section-") {
			ch.SectionID = args.Positionals[0]
		} else {
			ch.BacklogID = args.Positionals[0]
		}
	}
	for _, flag := range []string{"--title", "--name"} {
		if args.HasValue(flag) {
			v := args.Value(flag)
			if strings.TrimSpace(v) == "" || len(v) > userauth.MaxChangeBytes {
				return fail("이름 또는 제목을 확인하세요")
			}
			ch.Title = &v
		}
	}
	if args.HasValue("--section-id") {
		ch.SectionID = args.Value("--section-id")
		if !workChangeID.MatchString(ch.SectionID) {
			return fail("섹션 ID를 확인하세요")
		}
	}
	if args.HasValue("--attributes") {
		v, ok := userauth.ParseCLIAttributes("backlog."+cmd.name, args.Value("--attributes"))
		if !ok {
			return fail("백로그 속성과 JSON 형식을 확인하세요")
		}
		ch.Attributes = v
	}
	switch cmd.name {
	case "convert-work":
		switch args.Value("--to") {
		case "intake":
			if ch.SectionID != "" {
				return fail("대기로 전환할 때는 섹션을 지정할 수 없습니다")
			}
			ch.Action = "TO_INTAKE"
		case "backlog":
			ch.Action = "TO_BACKLOG"
		default:
			return fail("--to backlog 또는 --to intake를 선택하세요")
		}
	case "create":
		if ch.Title == nil {
			return fail("제목이 필요합니다")
		}
	case "update":
		if args.HasValue("--add-label-ids") || args.HasValue("--remove-label-ids") {
			if args.HasValue("--label-ids") || ch.Title != nil || ch.SectionID != "" || ch.Attributes != nil {
				return fail("태그 추가와 제거는 별도로 실행하세요")
			}
			seen := map[string]bool{}
			for flag, dest := range map[string]*[]string{"--add-label-ids": &ch.AddLabelIDs, "--remove-label-ids": &ch.RemoveLabelIDs} {
				if !args.HasValue(flag) {
					continue
				}
				for v := range strings.SplitSeq(args.Value(flag), ",") {
					if !workChangeID.MatchString(v) || seen[v] {
						return fail("태그 ID와 중복을 확인하세요")
					}
					seen[v] = true
					*dest = append(*dest, v)
				}
			}
			ch.Action = "LABELS"
			break
		}
		if args.HasValue("--label-ids") {
			ref, issue := workChangeReference(args, ch.BacklogID)
			if issue != nil {
				return c.fail(args.JSON, id, issue)
			}
			ids := []string{}
			if args.Value("--label-ids") != "" {
				seen := map[string]bool{}
				for label := range strings.SplitSeq(args.Value("--label-ids"), ",") {
					if !workChangeID.MatchString(label) || seen[label] {
						return fail("태그 ID와 중복 여부를 확인하세요")
					}
					seen[label] = true
					ids = append(ids, label)
				}
			}
			if ch.Title != nil || ch.SectionID != "" || ch.Attributes != nil {
				ch.LabelIDs = &ids
				break
			}
			plan := workChangePreview{Action: workCommandUpdate, WorkspaceID: ch.WorkspaceID, TeamID: ch.TeamID, Reference: ch.BacklogID, targetRequest: ref, Changes: userauth.WorkFields{BacklogOnly: true, LabelIDs: &ids}, DryRun: true}
			key := id
			if args.HasValue("--idempotency-key") {
				key = args.Value("--idempotency-key")
			}
			if !workRequestKey.MatchString(key) {
				return fail("요청 키를 확인하세요")
			}
			if !args.Bool("--dry-run") {
				return c.submitWorkChange(id, args, plan, key)
			}
			return c.succeed(args.JSON, contextcli.NewEnvelope(id, plan), func(w io.Writer, _ any) {
				fmt.Fprintf(w, "백로그 %s의 태그를 %d개로 교체합니다.\n", cliui.Safe(ch.BacklogID), len(ids))
			})
		}
		if ch.Title == nil && ch.SectionID == "" && ch.Attributes == nil {
			return fail("새 제목 또는 이동할 섹션 ID가 필요합니다")
		}
	case "section-create", "section-rename":
		if ch.Title == nil {
			return fail("--name으로 섹션 이름을 지정하세요")
		}
		if !args.HasValue("--position") {
			break
		}
		fallthrough
	case "section-move":
		pos, err := strconv.ParseInt(args.Value("--position"), 10, 32)
		if err != nil || pos < 1 {
			return fail("섹션 위치는 1 이상의 정수입니다")
		}
		idx := int(pos - 1)
		ch.Position = &idx
	}
	if args.HasValue("--reason") {
		reason := args.Value("--reason")
		if len(reason) > userauth.MaxChangeBytes {
			return fail("사유는 25 MiB까지 입력하세요")
		}
		ch.Reason = &reason
	}
	if args.HasValue("--idempotency-key") {
		ch.Key = args.Value("--idempotency-key")
		if !workRequestKey.MatchString(ch.Key) {
			return fail("중복 방지 키를 확인하세요")
		}
	}
	if args.Bool("--dry-run") {
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"dryRun": true, "change": ch}), func(w io.Writer, _ any) {
			if ch.LabelIDs != nil {
				fmt.Fprintf(w, "교체할 태그 %q\n", *ch.LabelIDs)
			}
			if ch.Attributes != nil || ch.Action == "LABELS" || cmd.name == "convert-work" {
				fmt.Fprintf(w, "%s %q +%q -%q\n", ch.Action, fmt.Sprint(ch.Attributes), ch.AddLabelIDs, ch.RemoveLabelIDs)
			}
			if cmd.name == "section-delete" {
				effect := "빈 섹션만 삭제합니다. 활성 백로그 항목이 있으면 중단합니다."
				if ch.IncludeItems {
					effect = "섹션을 삭제하고 이 섹션의 활성 백로그 항목도 모두 휴지통으로 옮깁니다."
				}
				fmt.Fprintf(w, "미리보기 · %s · 워크스페이스 %s · 팀 %s · 섹션 %s\n", effect, ch.WorkspaceID, ch.TeamID, ch.SectionID)
				list := fmt.Sprintf("backlog list --team-id=%s --section-id=%s", ch.TeamID, ch.SectionID)
				fmt.Fprintln(w, "현재 항목 조회", userFollowUp(args, list))
				return
			}
			fmt.Fprintf(w, "미리보기 · %s · 워크스페이스 %s · 팀 %s · %s %s\n", cmd.summary, ch.WorkspaceID, ch.TeamID, cliui.Safe(ch.BacklogID), cliui.Safe(ch.SectionID))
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
	ctx, receipt := userauth.WithPlanningReceipt(ctx, ch)
	saved, err := session.ChangeBacklog(ctx, ch)
	if err != nil {
		var e *userauth.Error
		if errors.As(err, &e) {
			switch e.Code {
			case "WORK_CHANGE_DENIED":
				return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodePermissionDenied, "백로그 관리 권한이 없습니다", usage))
			case "WORK_CHANGE_CONFLICT":
				return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeConflict, "섹션에 항목이 있거나 요청 키가 사용됐습니다", "현재 섹션과 입력값을 다시 확인하세요"))
			case "WORK_CHANGE_INVALID":
				return fail("입력 및 현재 백로그 상태를 확인하세요")
			case "WORK_CHANGE_UNCONFIRMED":
				return c.fail(args.JSON, id, unconfirmedChange("백로그 저장 결과를 확인할 수 없습니다", "먼저 변경 결과를 조회하세요. 재시도할 때는 같은 입력과 --idempotency-key "+ch.Key+"를 사용하세요"))
			}
		}
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	out := map[string]any{"id": saved, "idempotencyKey": ch.Key}
	if ch.Action == "CANCEL" || ch.Action == "RESTORE" {
		out["cancelled"], out["backlog_id"], out["team_id"] = ch.Action == "CANCEL", saved, ch.TeamID
	}
	addPlanningFields(out, ch)
	receipt.AddTo(out, ch)
	addPlanningLink(args, out, receipt)
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, out), func(w io.Writer, _ any) { fmt.Fprintln(w, cliui.Safe(saved)) })
}
