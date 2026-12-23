package main

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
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
		for _, item := range scope.Works {
			if item.ID != scope.RootID || item.Comments == nil {
				continue
			}
			if q, ok := sel.contextCommentsRequest(item.Comments.ContentView()); ok {
				if item.TeamID != nil {
					q.TeamID = *item.TeamID
				}
				ref := userV2Reference(args, item.ID, q.TeamID)
				ref.WorkspaceID = scope.WorkspaceID
				page, err := session.ScopeCommentsV2(ctx, ref, q)
				if err != nil {
					return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
				}
				item.Comments = &page
			}
			break
		}
		payload := map[string]any{"mode": "user", "live": true, "context": scope}
		for _, root := range scope.Works {
			if root.ID == scope.RootID {
				if slices.Contains(sel.include, "detail") {
					if err := contextDetailV2(&root.Details, scope.WorkspaceID, root.ID, !sel.includes("body"), func() (userapi.WorkV2, error) {
						ref := userV2Reference(args, root.ID, team)
						ref.WorkspaceID = scope.WorkspaceID
						return session.WorkV2(ctx, ref)
					}); err != nil {
						return c.fail(args.JSON, requestID, workReadError(args, err))
					}
				}
				sel.attachRoot(args, payload, scope.WorkspaceID, root.ID, root.Details)
				break
			}
		}
		env := contextcli.NewEnvelope(requestID, payload)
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
	for _, item := range scope.Works {
		if item.ID != scope.RootID || item.Comments == nil {
			continue
		}
		if q, ok := sel.contextCommentsRequest(*item.Comments); ok {
			q.TeamID = item.TeamID
			page, err := session.ScopeComments(ctx, q, args.Workspace)
			if err != nil {
				return c.fail(args.JSON, requestID, workReadError(args, err))
			}
			item.Comments = &page
		}
		break
	}

	payload := map[string]any{"mode": "user", "live": true, "context": scope}
	for _, root := range scope.Works {
		if root.ID == scope.RootID {
			if slices.Contains(sel.include, "detail") {
				if err := contextParents(&root.Details, root.ID, func() (userapi.Work, error) { return session.Work(ctx, root.ID, team, args.Workspace) }); err != nil {
					return c.fail(args.JSON, requestID, workReadError(args, err))
				}
			}
			sel.attachRoot(args, payload, args.Workspace, root.ID, root.Details)
			break
		}
	}
	env := contextcli.NewEnvelope(requestID, payload)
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

// A scope embeds the first 20 comments. Expanding an incomplete page (or
// changing a deferred selector) needs the original version and root locator.
func (s readSelection) contextCommentsRequest(page userapi.ReadScopeCommentPage) (userapi.ReadScopeCommentsRequest, bool) {
	if !s.limitComments || s.comments == 0 || s.comments == page.Limit || page.Version == "" || page.ContentPage == nil && (s.comments < page.Limit || page.NextPage == nil) {
		return userapi.ReadScopeCommentsRequest{}, false
	}
	return userapi.ReadScopeCommentsRequest{ResourceID: page.ResourceID, ResourceKind: page.ResourceKind, Version: page.Version, Page: 1, Limit: s.comments}, true
}

// The context schema only carries shallow parent references. Enrich the
// root from a scoped work read and never combine different revisions.
func contextParents(details *json.RawMessage, id string, fetch func() (userapi.Work, error)) error {
	var target struct {
		ID, UpdatedAt            string
		Milestone, Project, Task *userapi.WorkParent
	}
	if len(*details) == 0 || string(*details) == "null" {
		return nil
	}
	if err := json.Unmarshal(*details, &target); err != nil {
		return userapi.ErrInvalidResponse
	}
	if target.Milestone == nil && target.Project == nil && target.Task == nil {
		return nil
	}
	if target.ID != id || target.UpdatedAt == "" {
		return userapi.ErrInvalidResponse
	}
	w, err := fetch()
	if err != nil {
		return err
	}
	if w.ID != id || w.UpdatedAt != target.UpdatedAt {
		return userapi.ErrInvalidResponse
	}
	var out map[string]json.RawMessage
	if err = json.Unmarshal(*details, &out); err != nil {
		return userapi.ErrInvalidResponse
	}
	for _, p := range []struct {
		key            string
		original, full *userapi.WorkParent
	}{
		{"milestone", target.Milestone, w.Milestone}, {"project", target.Project, w.Project}, {"task", target.Task, w.Task},
	} {
		if p.original == nil {
			continue
		}
		if p.full == nil || p.original.ID == "" || p.original.ID != p.full.ID {
			return userapi.ErrInvalidResponse
		}
		if out[p.key], err = json.Marshal(p.full); err != nil {
			return err
		}
	}
	*details, err = json.Marshal(out)
	return err
}
