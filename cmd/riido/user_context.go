package main

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

func (c contextIO) runUserContext(raw []string) error {
	requestID := contextcli.NewRequestID()
	args, cliErr := c.parseUserWorkArgs(raw, contextcli.ArgSpec{Values: []string{"--work", "--team-id", "--locator-version", "--include", "--comments-limit", "--budget-chars", "--known-digest"}, Bools: []string{"--digest"}}, true)
	if cliErr != nil {
		return c.fail(wantsJSON(raw), requestID, cliErr)
	}
	if args.Help {
		printContextGroupUsage(c.stderr)
		return nil
	}
	sel, ok := readSelectionArgs(args)
	if !ok {
		return c.fail(args.JSON, requestID, selectionUsage())
	}
	work, team, cliErr := userContextArguments(args)
	if cliErr != nil {
		return c.fail(args.JSON, requestID, cliErr)
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	version, err := relatedReadVersion(ctx, session, &args, work, team)
	if err != nil {
		return c.fail(args.JSON, requestID, workReadError(args, err))
	}
	if version == 2 {
		scope, err := session.ContextV2(ctx, userV2Reference(args, work, team))
		if err != nil {
			return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
		}
		env := contextcli.NewEnvelope(requestID, map[string]any{"mode": "user", "live": true, "context": scope})
		if scope.Status == "partial" {
			env.Warnings = append(env.Warnings, contextcli.Warning{Code: "CONTEXT_INCOMPLETE", Message: "일부 자료를 완전히 읽지 못했습니다. 각 자료의 상태와 다음 페이지를 확인하세요"})
		}
		if scopeHasDeferredContent(scope.ContentView()) {
			env.Warnings = append(env.Warnings, deferredContentWarning())
		}
		if sel.active {
			return c.selectedRead(env, "context", scope, sel)
		}
		return c.succeed(args.JSON, env, contextV2View(c.stdout, scope))
	}
	scope, err := session.Context(ctx, work, team, args.Workspace)
	if err != nil {
		return c.fail(args.JSON, requestID, workReadError(args, err))
	}
	env := contextcli.NewEnvelope(requestID, map[string]any{"mode": "user", "live": true, "context": scope})
	if scope.Status == "partial" {
		env.Warnings = append(env.Warnings, contextcli.Warning{Code: "CONTEXT_INCOMPLETE", Message: "일부 자료를 완전히 읽지 못했습니다. 각 자료의 상태와 다음 페이지를 확인하세요"})
	}
	if scopeHasDeferredContent(scope) {
		env.Warnings = append(env.Warnings, deferredContentWarning())
	}
	if sel.active {
		return c.selectedRead(env, "context", scope, sel)
	}
	return c.succeed(args.JSON, env, contextView(c.stdout, scope))
}

func userContextArguments(args contextcli.Args) (string, string, *contextcli.CLIError) {
	if args.HasValue("--cursor") {
		return "", "", contextcli.Fail(contextcli.CodeUnsupported, "사용자 맥락 조회에 스냅샷 cursor를 사용할 수 없습니다", "작업 키나 ID를 지정하세요")
	}
	return relatedWorkTarget(args, args.Value("--work"))
}
