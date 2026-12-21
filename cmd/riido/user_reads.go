package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (c contextIO) runUserWhoami(raw []string) error {
	requestID := contextcli.NewRequestID()
	args, settings, cliErr := c.parseSettings(raw, contextcli.ArgSpec{})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), requestID, cliErr)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, "  riido whoami [--json]")
		return nil
	}
	if cliErr := checkUserOptions(args); cliErr != nil {
		return c.fail(args.JSON, requestID, cliErr)
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	identity, err := session.Whoami(ctx)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	view := whoamiWorkspaces{}
	if settings != nil {
		view.defaultID = settings.resolved.Workspace
	}
	// Names appear only in the terminal read view; pipes, files, TERM=dumb and
	// RIIDO_CLI_PLAIN=1 print the unchanged JSON, so they skip the lookup.
	if !args.JSON && humanTerminal(c.stdout).Interactive {
		view.names = whoamiWorkspaceNames(ctx, session, identity.LastViewedWorkspaceID, view.defaultID)
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(requestID, map[string]any{"mode": "user", "identity": identity}), whoamiView(c.stdout, identity, view))
}

func (c contextIO) runUserWork(raw []string) error {
	requestID := contextcli.NewRequestID()
	args, cliErr := c.parseUserWorkArgs(raw, contextcli.ArgSpec{MaxPositionals: 1, Values: []string{"--team-id", "--locator-version", "--include-body", "--fields", "--view", "--known-digest"}, Bools: []string{"--digest"}}, true)
	if cliErr != nil {
		return c.fail(wantsJSON(raw), requestID, cliErr)
	}
	if args.Help {
		printWorkUsage(c.stderr)
		return nil
	}
	if len(args.Positionals) != 1 {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "작업 키나 ID가 필요합니다", "riido work get --help"))
	}
	sel, ok := readSelectionArgs(args)
	if !ok || !validBodyView(args) || sel.compact && args.HasValue("--fields") {
		return c.fail(args.JSON, requestID, selectionUsage())
	}
	var fields []string
	if args.HasValue("--fields") {
		if !args.JSON {
			return c.fail(false, requestID, contextcli.Fail(contextcli.CodeUsage, "필드 선택은 JSON 출력에서만 가능합니다", "--json --fields id,title"))
		}
		fields = strings.Split(args.Value("--fields"), ",")
		for _, k := range fields {
			if strings.TrimSpace(k) == "" {
				return c.fail(true, requestID, contextcli.Fail(contextcli.CodeUsage, "빈 필드 이름은 사용할 수 없습니다", "--fields id,title"))
			}
		}
	}
	work, team, cliErr := workDetailTarget(args, args.Positionals[0])
	if cliErr != nil {
		return c.fail(args.JSON, requestID, cliErr)
	}
	if args.HasValue("--cursor") {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUnsupported, "work get에는 cursor를 사용할 수 없습니다", "작업 키나 ID를 지정하세요"))
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	if version, _ := userLocatorVersion(args); version == 2 {
		result, err := session.WorkV2(ctx, userV2Reference(args, work, team))
		if err != nil {
			return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
		}
		if args.Value("--include-body") == "false" {
			result.Description = ""
			result.Document = nil
		}
		if len(fields) > 0 {
			return c.projectWork(requestID, result, result.Work, fields, sel)
		}
		env := workReadEnvelope(requestID, result, result.Work)
		if data, ok := env.Data.(map[string]any); ok {
			workspace := result.WorkspaceID
			if workspace == "" {
				workspace = args.Workspace
			}
			sel.attachLink(args, data, workspace, result.ComponentType, result.ID, result.KeyNumber)
		}
		if sel.active {
			return c.selectedRead(env, "work", result, sel)
		}
		return c.succeed(args.JSON, env, workV2View(c.stdout, result))
	}
	result, err := session.Work(ctx, work, team, args.Workspace)
	if err != nil {
		return c.fail(args.JSON, requestID, workReadError(args, err))
	}
	if args.Value("--include-body") == "false" {
		result.Description = ""
		result.Document = nil
	}
	if len(fields) > 0 {
		return c.projectWork(requestID, result, result, fields, sel)
	}
	env := workReadEnvelope(requestID, result, result)
	if data, ok := env.Data.(map[string]any); ok {
		workspace := result.WorkspaceID
		if workspace == "" {
			workspace = args.Workspace
		}
		sel.attachLink(args, data, workspace, result.ComponentType, result.ID, result.KeyNumber)
	}
	if sel.active {
		return c.selectedRead(env, "work", result, sel)
	}
	return c.succeed(args.JSON, env, workView(c.stdout, result))
}

func workReadEnvelope(id string, data any, w userapi.Work) contextcli.Envelope {
	env := contextcli.NewEnvelope(id, map[string]any{"mode": "user", "work": data})
	if (w.ComponentType == "task" || w.ComponentType == "subtask") && w.Status != nil {
		switch w.Status.StatusType {
		case "completed", "started", "unstarted", "notStarted", "inProgress", "backlog", "in_progress", "todo":
			if (w.Status.StatusType == "completed") != w.IsDone {
				env.Warnings = append(env.Warnings, contextcli.Warning{Code: "WORK_COMPLETION_MISMATCH", Message: "작업 상태와 isDone 값이 다릅니다. 재처리 전에 팀과 완료 여부를 확인하세요."})
			}
		}
	}
	return env
}

func (c contextIO) projectWork(id string, data any, work userapi.Work, fields []string, sel readSelection) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err = json.Unmarshal(b, &all); err != nil {
		return err
	}
	selected := map[string]json.RawMessage{}
	for _, field := range fields {
		key := strings.TrimSpace(field)
		v, ok := all[key]
		if !ok {
			return c.fail(true, id, contextcli.Fail(contextcli.CodeUsage, "결과에 없는 필드입니다", "work get --json으로 사용 가능한 필드 이름을 확인하세요"))
		}
		selected[key] = v
	}
	if sel.active {
		return c.selectedRead(workReadEnvelope(id, selected, work), "work", selected, sel)
	}
	return c.succeed(true, workReadEnvelope(id, selected, work), workView(c.stdout, work))
}
