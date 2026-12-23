package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (c contextIO) runUserSearch(raw []string) error {
	requestID := contextcli.NewRequestID()
	args, cliErr := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, Values: []string{"--query", "--page", "--budget", "--locator-version", "--team-ids", "--project-ids", "--component-types", "--is-done", "--search-mode"}, Bools: []string{"--include-snippet"}, AllowLimit: true})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), requestID, cliErr)
	}
	if args.Help {
		printWorkUsage(c.stderr)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUnsupported, "work search는 사용자 모드에서만 지원합니다", "배정된 작업은 riido context get으로 읽으세요. 워크스페이스 전체 검색은 사용자 터미널에서 실행하세요"))
	}
	if args.HasValue("--page") || args.HasValue("--budget") {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUnsupported, "작업 검색은 page/budget을 지원하지 않습니다", "nextCursor를 --cursor로 이어 읽으세요"))
	}
	q := userapi.WorkSearchRequest{WorkspaceID: args.Workspace, Query: args.Value("--query"), Cursor: args.Cursor, Limit: 20}
	if args.HasValue("--team-ids") || args.HasValue("--project-ids") || args.HasValue("--component-types") || args.HasValue("--is-done") || args.Bool("--include-snippet") || args.HasValue("--search-mode") {
		opt := &userapi.SearchOptions{Mode: args.Value("--search-mode"), IncludeSnippet: args.Bool("--include-snippet")}
		for name, dst := range map[string]*[]string{"--team-ids": &opt.TeamIDs, "--project-ids": &opt.ProjectIDs, "--component-types": &opt.ComponentTypes} {
			if args.HasValue(name) {
				*dst = strings.Split(args.Value(name), ",")
			}
		}
		if args.HasValue("--is-done") {
			value := args.Value("--is-done")
			if value != "true" && value != "false" {
				return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "완료 여부는 true 또는 false입니다.", "--is-done false"))
			}
			done := value == "true"
			opt.IsDone = &done
		}
		if !opt.Valid() {
			return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "검색 범위와 필터 값을 확인하세요.", "riido work search --help"))
		}
		q.Options = opt
	}
	q.LocatorVersion, cliErr = userLocatorVersion(args)
	if cliErr != nil {
		return c.fail(args.JSON, requestID, cliErr)
	}
	if args.HasValue("--limit") {
		limit, err := strconv.Atoi(args.Value("--limit"))
		if err != nil || strconv.Itoa(limit) != args.Value("--limit") || limit < 1 || limit > 100 {
			return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "limit은 1~100 정수여야 합니다", "--limit 20"))
		}
		q.Limit = limit
	}
	if !args.HasValue("--workspace") || !q.Valid() {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "워크스페이스 ID와 1~200자 검색어가 필요합니다", "riido work search --workspace <WORKSPACE-ID> --query <TEXT>"))
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	firstMatches := !args.JSON && !args.HasValue("--limit") && humanTerminal(c.stdout).Interactive
	result, err := followWorkSearch(ctx, session.Search, q, firstMatches)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	result.Count = len(result.Items)
	matches := prioritizeSearchKey(result.Items, q.NormalizedQuery())
	data := map[string]any{"mode": "user", "live": true, "search": result}
	const ambiguity = "같은 작업 번호가 여러 건입니다. 임의로 선택하지 말고 팀과 작업 ID를 확인하세요."
	if len(matches) > 1 {
		data["search"] = struct {
			*userapi.WorkSearchPage
			ExactKeyMatches []*userapi.WorkSearchItem `json:"exact_key_matches"`
			AmbiguityNote   string                    `json:"ambiguity_note"`
		}{result, matches, ambiguity}
	}
	var exact string
	if q.Options == nil && len(matches) == 0 && !result.Complete && q.Cursor == "" {
		// A match beyond the scan window must not displace a paged item.
		if ref, e := contextcli.ParseWorkRef(strings.ToUpper(q.NormalizedQuery())); e == nil && ref.Kind == contextcli.WorkRefKey {
			match, lookupErr := session.ExactWorkKey(ctx, userapi.WorkReferenceRequest{WorkspaceID: q.WorkspaceID, Reference: ref.Value, LocatorVersion: q.LocatorVersion})
			if lookupErr == nil && strings.EqualFold(match.Key, ref.Value) {
				data["exactMatch"] = match
				exact = cliui.Safe(match.Key + " · " + match.ID)
			}
		}
	}
	env := contextcli.NewEnvelope(requestID, data)
	env.Page = &contextcli.Page{Limit: result.Limit, Truncated: !result.Complete}
	if result.NextCursor != nil {
		env.Page.NextCursor = *result.NextCursor
	}
	partial := !result.Complete && len(result.Items) < result.Limit && (!firstMatches || len(result.Items) == 0)
	if partial {
		env.Warnings = append(env.Warnings, contextcli.Warning{Code: "SEARCH_INCOMPLETE", Message: "시간 제한 또는 후속 조회 실패로 일부만 검색했습니다. 같은 조건에 --cursor를 추가해 이어 읽으세요."})
	}
	err = c.succeed(args.JSON, env, func(w io.Writer, _ any) {
		if len(matches) > 1 {
			fmt.Fprintln(w, ambiguity)
		}
		if exact != "" {
			fmt.Fprintln(w, "번호 일치 · "+exact)
		}
		fmt.Fprintf(w, "워크스페이스 %q 검색 %q\n", result.WorkspaceID, result.Query)
		for _, item := range result.Items {
			fmt.Fprintf(w, "  %q ", item.Kind)
			if item.Key != nil {
				fmt.Fprintf(w, "%q · ", *item.Key)
			}
			if item.Snippet != nil {
				fmt.Fprintf(w, "발췌 %q · ", cliui.Safe(*item.Snippet))
			}
			if item.TeamID == nil {
				fmt.Fprintf(w, "%q (id=%q, workspace=%q, matched=%q)\n", *item.Title, item.ID, result.WorkspaceID, item.MatchedFields)
			} else {
				fmt.Fprintf(w, "%q (id=%q, team=%q, matched=%q)\n", *item.Title, item.ID, *item.TeamID, item.MatchedFields)
			}
		}
		if result.Complete && len(result.Items) == 0 {
			fmt.Fprintln(w, "  검색 결과가 없습니다.")
		}
		if partial {
			fmt.Fprintln(w, "검색을 끝까지 마치지 못했습니다. 지금까지 찾은 결과입니다.")
		}
		if result.NextCursor != nil {
			if q.LocatorVersion == 2 {
				fmt.Fprintln(w, "다음 요청에도 --locator-version 2를 유지하세요.")
			}
			fmt.Fprintf(w, "다음 페이지: 같은 --workspace, --query, --limit 값과 필터를 유지하고 --cursor %q 를 추가하세요.\n", *result.NextCursor)
		}
	})
	if err == nil && partial {
		return reportedExit{code: contextcli.ExitIncomplete}
	}
	return err
}

// Reorder the validated display page only. The cursor still belongs to the server.
func prioritizeSearchKey(items []*userapi.WorkSearchItem, query string) []*userapi.WorkSearchItem {
	var matches []*userapi.WorkSearchItem
	first := -1
	for i, item := range items {
		if item.Key != nil && strings.EqualFold(*item.Key, query) || item.KeyNumber != nil && strings.EqualFold(*item.KeyNumber, query) {
			if first < 0 {
				first = i
			}
			matches = append(matches, item)
		}
	}
	if first > 0 {
		copy(items[1:first+1], items[:first])
		items[0] = matches[0]
	}
	return matches
}
