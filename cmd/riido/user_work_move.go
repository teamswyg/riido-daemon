package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const workMoveUsage = "riido work move <KEY|ID|URL> --workspace <ID> --team-id <ID> (--project-id <ID>|--milestone-id <ID>|--clear-project|--clear-milestone) [--dry-run|--confirm --idempotency-key <KEY>]"

func (c contextIO) runWorkMove(raw []string) error {
	id := contextcli.NewRequestID()
	vals := []string{"--team-id", "--project-id", "--milestone-id", "--idempotency-key"}
	args, e := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, AllowHyphenID: true, Values: vals, UniqueValues: vals, Bools: []string{"--clear-project", "--clear-milestone", "--dry-run", "--confirm"}})
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if args.Help {
		fmt.Fprintln(c.stdout, workMoveUsage)
		return nil
	}
	fail := func(msg string) error {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, msg, workMoveUsage))
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "작업 소속 변경은 개인 CLI에서 사용할 수 있습니다.", workMoveUsage))
	}
	if len(args.Positionals) != 1 {
		return fail("옮길 작업의 키나 ID, 또는 URL을 지정하세요.")
	}
	ref, e := workChangeReference(args, args.Positionals[0])
	if e != nil {
		return c.fail(args.JSON, id, e)
	}
	if ref.WorkURL != nil {
		args.Workspace = ref.WorkURL.Workspace
	}
	move := userauth.ProjectMove{TeamID: args.Value("--team-id")}
	var detail string
	count := 0
	for _, o := range []struct{ flag, kind, label string }{
		{"--project-id", "project", "프로젝트 바로 아래로 이동"},
		{"--milestone-id", "milestone", "목표 아래로 이동"},
		{"--clear-project", "no_project", "프로젝트와 목표에서 빼기"},
		{"--clear-milestone", "no_milestone", "목표에서 빼고 현재 프로젝트 유지"},
	} {
		if args.HasValue(o.flag) || args.Bool(o.flag) {
			count++
			move.Destination, detail = o.kind, o.label
			if args.HasValue(o.flag) {
				v := args.Value(o.flag)
				move.DestinationID = &v
			}
		}
	}
	key := args.Value("--idempotency-key")
	if count != 1 || !move.Valid() || !workChangeID.MatchString(args.Workspace) {
		return fail("워크스페이스와 팀을 확인하고 이동할 곳을 하나만 선택하세요.")
	}
	if len(key) > 128 || strings.TrimSpace(key) != key || args.Bool("--confirm") && (key == "" || args.Bool("--dry-run")) {
		return fail("저장하려면 --confirm과 요청 키를 함께 지정하세요.")
	}
	if !args.Bool("--confirm") {
		data := map[string]any{"mode": "user", "completed": false, "workspaceId": args.Workspace, "work": ref.Reference, "move": move}
		if args.Bool("--dry-run") {
			session, err := c.openUserSession(args)
			if err != nil {
				return c.fail(args.JSON, id, userAuthErrorFor(args, err))
			}
			ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
			defer cancel()
			ref.WorkspaceID, ref.TeamID, ref.LocatorVersion = args.Workspace, move.TeamID, 2
			w, err := session.WorkV2(ctx, ref)
			if err != nil {
				return c.fail(args.JSON, id, userAuthErrorFor(args, err))
			}
			if w.ComponentType != "task" && w.ComponentType != "subtask" {
				return fail("작업 또는 하위 작업을 지정하세요.")
			}
			var destination userapi.WorkV2
			if move.DestinationID != nil {
				destination, err = session.MoveDestination(ctx, args.Workspace, *move.DestinationID)
				if err != nil {
					return c.fail(args.JSON, id, userAuthErrorFor(args, err))
				}
				if destination.ComponentType != move.Destination {
					return fail("이동할 프로젝트 또는 목표의 종류를 확인하세요.")
				}
			}
			expected := expectedWorkMove(w, move.Destination, destination)
			data["currentRelations"] = moveRelations{Task: w.Task, Project: w.Project, Milestone: w.Milestone}
			data["expectedRelations"] = expected
			data["mayDetachParent"] = w.Task != nil && expected.Task == nil
			data["childMilestonePolicy"] = "keep_if_valid_in_destination_project"
			if w.Task != nil && expected.Task == nil {
				detail += " · 프로젝트가 달라져 상위 작업 연결 해제 예정"
			} else if w.Task != nil {
				detail += " · 상위 작업 연결 유지 예정"
			}
			if w.Task != nil {
				detail += " · 상위 작업 " + cliui.Safe(w.Task.ID)
			}
			if w.Project != nil {
				detail += " · 기존 프로젝트 " + cliui.Safe(w.Project.ID)
			}
			if w.Milestone != nil {
				detail += " · 기존 목표 " + cliui.Safe(w.Milestone.ID)
			}
		}
		env := contextcli.NewEnvelope(id, data)
		env.Warnings = append(env.Warnings, contextcli.Warning{Code: "WORK_MOVE_RELATIONS", Message: "프로젝트가 달라지면 상위 작업 연결이 풀립니다. 하위 작업의 기존 목표는 이동한 프로젝트에서도 유효한 경우 유지됩니다."})
		return c.succeed(args.JSON, env, func(w io.Writer, _ any) {
			fmt.Fprintf(w, "작업 소속 변경 미리보기 · %s\n워크스페이스 %s · 팀 %s\n%s", ref.Reference, args.Workspace, move.TeamID, detail)
			if move.DestinationID != nil {
				fmt.Fprintf(w, " · %s", *move.DestinationID)
			}
			fmt.Fprintln(w, "\n하위 작업은 같은 프로젝트로 이동하며 유효한 기존 목표를 유지합니다. 새 목표는 자동 적용되지 않습니다. 저장하려면 --confirm --idempotency-key <KEY>를 지정하세요.")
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
	saved, err := service.MoveWork(ctx, args.Workspace, key, ref, move)
	return c.finishWorkChange(id, args, workMoveUsage, args.Workspace, move.TeamID, key, saved, err)
}

type moveRelations struct {
	Task      *userapi.WorkParent `json:"task"`
	Project   *userapi.WorkParent `json:"project"`
	Milestone *userapi.WorkParent `json:"milestone"`
}

// A child can have its own milestone, but must share its parent's project.
func expectedWorkMove(work userapi.WorkV2, kind string, destination userapi.WorkV2) moveRelations {
	next := moveRelations{Task: work.Task}
	switch kind {
	case "milestone":
		next.Milestone = &userapi.WorkParent{ID: destination.ID}
		next.Project = destination.Project
	case "project":
		next.Project = &userapi.WorkParent{ID: destination.ID}
	case "no_milestone":
		next.Project = work.Project
	}
	if (work.Project == nil) != (next.Project == nil) || (work.Project != nil && next.Project != nil && work.Project.ID != next.Project.ID) {
		next.Task = nil
	}
	return next
}
