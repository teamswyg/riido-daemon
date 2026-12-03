package main

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

var workChangeID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

var workChangeUsage = map[workCommand]string{
	workCommandCreate: "riido work create --title <TEXT> --workspace <ID> --team-id <ID> [--description <TEXT>] [--member-ids <IDs>] [--label-ids <IDs>] [--status-id <ID>] --dry-run",
	workCommandUpdate: "riido work update <KEY|ID> --workspace <ID> --team-id <ID> [--title <TEXT>] [--description <TEXT>] [--member-ids <IDs>] [--label-ids <IDs>] [--status-id <ID>] --dry-run",
	workCommandStart:  "riido work start <KEY|ID> --workspace <ID> --team-id <ID> [--status-id <ID>] --dry-run",
	workCommandDone:   "riido work done <KEY|ID> --workspace <ID> --team-id <ID> [--status-id <ID>] --dry-run",
}

type workChangePreview struct {
	Action      workCommand    `json:"action"`
	WorkspaceID string         `json:"workspaceId"`
	TeamID      string         `json:"teamId"`
	Reference   string         `json:"reference,omitempty"`
	Changes     map[string]any `json:"changes"`
	DryRun      bool           `json:"dryRun"`
}

func (c contextIO) runUserWorkChange(action workCommand, raw []string) error {
	id := contextcli.NewRequestID()
	usage := workChangeUsage[action]
	fields := []string{"--team-id", "--status-id"}
	create := action == workCommandCreate
	edit := action == workCommandUpdate
	if create || edit {
		fields = append(fields, "--title", "--description", "--member-ids", "--label-ids")
	}
	args, cliErr := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Values: fields, Bools: []string{"--dry-run"}})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), id, cliErr)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, usage)
		return nil
	}
	fail := func(message string) error {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, message, usage))
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "사용자 CLI에서 사용할 수 있습니다", usage))
	}
	if !workChangeID.MatchString(args.Workspace) || !workChangeID.MatchString(args.Value("--team-id")) {
		return fail("대상 워크스페이스와 팀 ID가 필요합니다")
	}
	plan := workChangePreview{Action: action, WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), Changes: map[string]any{}, DryRun: true}
	if create {
		if len(args.Positionals) != 0 || strings.TrimSpace(args.Value("--title")) == "" {
			return fail("새 작업의 제목이 필요합니다")
		}
	} else {
		if len(args.Positionals) != 1 {
			return fail("기존 작업의 키 또는 ID가 필요합니다")
		}
		ref, err := contextcli.ParseWorkRef(args.Positionals[0])
		if err != nil {
			return c.fail(args.JSON, id, err)
		}
		plan.Reference = ref.Value
	}
	if args.HasValue("--title") {
		title := args.Value("--title")
		if strings.TrimSpace(title) == "" {
			return fail("제목은 비워 둘 수 없습니다")
		}
		plan.Changes["title"] = title
	}
	if args.HasValue("--description") {
		plan.Changes["description"] = args.Value("--description")
	}
	if args.HasValue("--status-id") {
		status := args.Value("--status-id")
		if !workChangeID.MatchString(status) {
			return fail("상태 ID를 확인하세요")
		}
		plan.Changes["statusId"] = status
	}
	for _, field := range []struct{ flag, key string }{{"--member-ids", "memberIds"}, {"--label-ids", "labelIds"}} {
		if !args.HasValue(field.flag) {
			continue
		}
		values := []string{}
		if v := args.Value(field.flag); v != "" {
			for id := range strings.SplitSeq(v, ",") {
				if !workChangeID.MatchString(id) || slices.Contains(values, id) {
					return fail(field.flag + "의 ID가 잘못됐거나 중복됐습니다")
				}
				values = append(values, id)
			}
		}
		plan.Changes[field.key] = values
	}
	if edit && len(plan.Changes) == 0 {
		return fail("변경할 값을 지정하세요")
	}
	if !args.Bool("--dry-run") {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "이 개발 버전은 작업 변경 입력의 미리보기를 제공합니다", usage))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, plan), func(w io.Writer, _ any) {
		fmt.Fprintf(w, "입력 미리보기 · %s · 워크스페이스 %s · 팀 %s", action, cliui.Safe(plan.WorkspaceID), cliui.Safe(plan.TeamID))
		if plan.Reference != "" {
			fmt.Fprintf(w, " · %s", cliui.Safe(plan.Reference))
		}
		body, _ := json.MarshalIndent(plan.Changes, "", "  ")
		fmt.Fprintf(w, "\n%s\n", cliui.Safe(string(body)))
	})
}
