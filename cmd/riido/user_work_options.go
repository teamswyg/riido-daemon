package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (c contextIO) runUserWorkOptions(raw []string) error {
	if len(raw) > 0 && raw[0] == "workspace-members" {
		return c.runInspect(raw[0], raw[1:])
	}
	id := contextcli.NewRequestID()
	args, settings, cliErr := c.parseSettingsWithTeamDefault(raw, contextcli.ArgSpec{UseWorkspace: true, AllowLimit: true, MaxPositionals: 1, Bools: []string{"--with-updated-at", "--include-members"}, Values: []string{"--team-id", "--page", "--kinds", "--is-removed", "--view"}}, false)
	if cliErr != nil {
		return c.fail(wantsJSON(raw), id, cliErr)
	}
	if args.Help {
		printWorkUsage(c.stderr)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "사용자 모드에서 작업 옵션을 볼 수 있습니다", "사용자 터미널에서 실행하세요"))
	}
	pagination := userapi.ActivityPagination{Page: "1", Limit: "20"}
	if args.HasValue("--page") {
		pagination.Page = args.Value("--page")
	}
	if args.HasValue("--limit") {
		pagination.Limit = args.Value("--limit")
	}
	q := userapi.WorkOptionsRequest{WithUpdatedAt: args.Bool("--with-updated-at"), WorkspaceID: args.Workspace, TeamID: args.Value("--team-id")}
	if len(args.Positionals) == 1 {
		q.Kind = args.Positionals[0]
	}
	kinds := []string{q.Kind}
	if args.HasValue("--kinds") {
		if q.Kind != "" {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "종류를 한 번만 지정하세요", "--kinds labels,statuses"))
		}
		kinds = strings.Split(args.Value("--kinds"), ",")
		q.Kind = kinds[0]
	}
	if !validReadView(args) || args.Bool("--include-members") && !slices.Contains(kinds, "teams") || args.HasValue("--is-removed") && (!slices.Contains(kinds, "labels") || !slices.Contains([]string{"true", "false"}, args.Value("--is-removed"))) {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "목록 종류와 옵션 조합을 확인하세요", "riido work options --help"))
	}
	workspacePair := q.TeamID == "" && len(kinds) == 2 && slices.Contains(kinds, "members") && slices.Contains(kinds, "teams")
	if workspacePair {
		q.Kind = "teams"
	}
	switch q.Kind {
	case "teams", "project-teams", "projects", "milestones":
		if args.HasValue("--team-id") {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "워크스페이스 목록에는 팀 ID를 지정할 수 없습니다", "--team-id를 빼고 --workspace로 조회하세요"))
		}
	case "members", "statuses", "task-templates", "labels", "priorities", "estimates":
		if !args.HasValue("--team-id") && settings != nil {
			q.TeamID = settings.resolved.Team
		}
		if q.TeamID == "" {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "이 목록은 팀 ID가 필요합니다", "work options teams로 팀 ID를 찾아 --team-id로 지정하세요"))
		}
	}
	if q.WithUpdatedAt && q.Kind != "projects" && q.Kind != "milestones" {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "--with-updated-at는 projects와 milestones에서만 사용할 수 있습니다", "--with-updated-at를 빼고 다시 조회하세요"))
	}
	q.Page, _ = strconv.Atoi(pagination.Page)
	q.Limit, _ = strconv.Atoi(pagination.Limit)
	for i, kind := range kinds {
		check := q
		check.Kind = kind
		if workspacePair && kind == "members" {
			continue
		}
		if !check.Valid() || slices.Contains(kinds[:i], kind) {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "같은 범위의 서로 다른 종류를 지정하세요", "riido work options --help"))
		}
	}
	if !q.Valid() || !pagination.Valid() || args.HasValue("--cursor") {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "목록 종류와 워크스페이스·팀 또는 페이지 값을 확인하세요", "riido work options --help"))
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	pages := make(map[string]*userapi.WorkOptionsPage, len(kinds))
	for _, kind := range kinds {
		q.Kind = kind
		if workspacePair && kind == "members" {
			data, e := session.Inspect(ctx, userapi.InspectRequest{Kind: "workspace-members", WorkspaceID: q.WorkspaceID})
			if e != nil {
				return c.fail(args.JSON, id, userAuthErrorFor(args, e))
			}
			var payload struct{ Members []json.RawMessage }
			if json.Unmarshal(data, &payload) != nil || payload.Members == nil {
				return c.fail(args.JSON, id, userAuthErrorFor(args, userapi.ErrInvalidResponse))
			}
			page := &userapi.WorkOptionsPage{WorkspaceID: q.WorkspaceID, Kind: "members", Page: q.Page, Items: []userapi.WorkOption{}}
			count := len(payload.Members)
			page.SourceCount = &count
			start := (q.Page - 1) * q.Limit
			for i, raw := range payload.Members {
				if i < start {
					continue
				}
				if i >= start+q.Limit {
					next := q.Page + 1
					page.NextPage = &next
					break
				}
				var member struct{ ID, Nickname string }
				if json.Unmarshal(raw, &member) != nil || member.ID == "" {
					return c.fail(args.JSON, id, userAuthErrorFor(args, userapi.ErrInvalidResponse))
				}
				page.Items = append(page.Items, userapi.WorkOption{ID: member.ID, Name: member.Nickname, Details: raw})
			}
			pages[kind] = page
			continue
		}
		if kind == "labels" && args.Value("--is-removed") == "true" {
			q.Kind = "removed-labels"
		}
		request := q
		request.Summary = args.JSON
		request.Full = args.Value("--view") == "full" && slices.Contains([]string{"labels", "statuses", "members", "priorities", "teams"}, kind)
		if args.Value("--view") == "full" && (kind == "projects" || kind == "milestones") {
			request.WithUpdatedAt = true
		}
		page, err := session.WorkOptions(ctx, request)
		if err != nil {
			return c.fail(args.JSON, id, userAuthErrorFor(args, err))
		}
		if kind == "teams" && args.Bool("--include-members") {
			for i, team := range page.Items {
				if request.Full {
					members, decodeErr := directoryMembers(team.Details)
					if decodeErr != nil {
						return c.fail(args.JSON, id, userAuthErrorFor(args, decodeErr))
					}
					page.Items[i].Members = &members
					continue
				}
				members := []userapi.WorkOption{}
				for n := 1; ; n++ {
					part, err := session.WorkOptions(ctx, userapi.WorkOptionsRequest{WorkspaceID: q.WorkspaceID, TeamID: team.ID, Kind: "members", Page: n, Limit: 100})
					if err != nil {
						return c.fail(args.JSON, id, userAuthErrorFor(args, err))
					}
					members = append(members, part.Items...)
					if part.NextPage == nil {
						break
					}
				}
				page.Items[i].Members = &members
			}
		}
		pages[kind] = page
	}
	var result any = pages
	if len(kinds) == 1 {
		result = pages[kinds[0]]
	}
	payload := map[string]any{"mode": "user", "workOptions": result}
	counts := map[string]int{}
	for kind, page := range pages {
		if page.SourceCount != nil {
			counts[kind] = *page.SourceCount
		}
		if len(page.LabelRows) > 0 {
			payload["labels"] = page.LabelRows
		}
	}
	if len(counts) > 0 {
		payload["counts"] = counts
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, payload), func(w io.Writer, _ any) {
		for _, kind := range kinds {
			page := pages[kind]
			if len(kinds) > 1 {
				fmt.Fprintln(w, kind)
			}
			for _, item := range page.Items {
				fmt.Fprintf(w, "%s  %s", cliui.Safe(item.ID), cliui.Safe(item.Name))
				if item.IsArchived != nil && *item.IsArchived {
					fmt.Fprint(w, "  (보관됨)")
				}
				if item.UpdatedAt != nil {
					fmt.Fprintf(w, "  %s", cliui.Safe(*item.UpdatedAt))
				}
				fmt.Fprintln(w)
				if item.Members != nil {
					for _, member := range *item.Members {
						fmt.Fprintln(w, "  ", cliui.Safe(member.ID), cliui.Safe(member.Name))
					}
				}
			}
			if len(page.Items) == 0 {
				fmt.Fprintln(w, "표시할 항목이 없습니다.")
			}
			if page.NextPage != nil {
				fmt.Fprintf(w, "다음 페이지: --page %d\n", *page.NextPage)
			}
		}
	})
}

func validReadView(a contextcli.Args) bool {
	return !a.HasValue("--view") || a.Value("--view") == "full" || a.Value("--view") == "compact"
}

// The workspace directory can include visible teams the caller has not joined.
// Their member cards are already scoped by the directory query.
func directoryMembers(details json.RawMessage) ([]userapi.WorkOption, error) {
	var directory struct {
		Members []struct {
			ID               string
			WorkspaceProfile struct{ Nickname string }
		}
	}
	if json.Unmarshal(details, &directory) != nil {
		return nil, userapi.ErrInvalidResponse
	}
	result := make([]userapi.WorkOption, 0, len(directory.Members))
	for _, card := range directory.Members {
		if card.ID == "" {
			return nil, userapi.ErrInvalidResponse
		}
		result = append(result, userapi.WorkOption{ID: card.ID, Name: card.WorkspaceProfile.Nickname})
	}
	return result, nil
}
