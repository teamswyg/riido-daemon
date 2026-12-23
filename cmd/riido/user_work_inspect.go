package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

var inspectUsage = map[string]string{
	"browse":            "riido work browse --workspace <ID> --type task|subtask|project|milestone|backlog|hierarchy [--team-id ID] [--section-id ID] [--archived | --include-archived] [--query TITLE] [--member-ids IDs] [--label-ids IDs] [--project-ids IDs] [--status-ids IDs] [--urgent low,high] [--importance 0,1,2,3,4,5] [--order-by FIELD (hierarchy: projectCompletionRate)] [--order asc|desc] [--page N] [--limit N] [--view compact|full] [--known-digest DIGEST] [--json]",
	"priorities":        "riido work priorities <ID> --workspace <ID> [--team-id <ID>] [--json]",
	"changes":           "riido work changes --workspace <ID> --team-id <ID> [--type deleted|period_changed] [--start-date DATE] [--end-date DATE] [--order asc|desc] [--page N] [--limit 1..100] [--json]",
	"workspace-members": "riido work options workspace-members --workspace <ID> [--json]",
	"backlog":           "riido backlog get <ID> [--get-document true|false] --workspace <ID> --team-id <ID> [--json [--view full|compact] [--digest] [--known-digest HASH]]",
}

func (c contextIO) runInspect(kind string, raw []string) error {
	id := contextcli.NewRequestID()
	spec := contextcli.ArgSpec{UseWorkspace: true}
	if kind != "workspace-members" {
		spec.Values = []string{"--team-id"}
	}
	if kind == "backlog" {
		spec.Values = append(spec.Values, "--view", "--known-digest", "--get-document")
		spec.Bools = []string{"--digest"}
	}
	if kind == "priorities" || kind == "backlog" {
		spec.MaxPositionals = 1
	}
	if kind == "browse" {
		spec.AllowLimit = true
		spec.Values = append(spec.Values, "--page", "--type", "--section-id", "--query", "--member-ids", "--label-ids", "--project-ids", "--status-ids", "--urgent", "--importance", "--order-by", "--order", "--view", "--known-digest")
		spec.Bools = []string{"--archived", "--include-archived"}
	}
	if kind == "changes" {
		spec.AllowLimit = true
		spec.Values = append(spec.Values, "--page", "--type", "--start-date", "--end-date", "--order")
	}
	a, _, ce := c.parseSettingsWithTeamDefault(raw, spec, false)
	if ce != nil {
		return c.fail(wantsJSON(raw), id, ce)
	}
	usage := inspectUsage[kind]
	if a.Help {
		fmt.Fprintln(c.stderr, usage)
		return nil
	}
	if c.environment().Mode != contextcli.ModeUser {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "개인 CLI에서 조회하세요", usage))
	}
	q := userapi.InspectRequest{Kind: kind, WorkspaceID: a.Workspace, TeamID: a.Value("--team-id"), Page: 1, Limit: 20, ChangeType: a.Value("--type"), Start: a.Value("--start-date"), End: a.Value("--end-date"), Order: "DESC"}
	var sel readSelection
	if kind == "backlog" {
		var ok bool
		sel, ok = readSelectionArgs(a)
		if a.HasValue("--get-document") {
			v := a.Value("--get-document")
			if v != "true" && v != "false" {
				return c.fail(a.JSON, id, selectionUsage())
			}
			q.GetDocument = v == "true"
		} else {
			q.GetDocument = a.Value("--view") == "full"
		}
		if !ok {
			return c.fail(a.JSON, id, selectionUsage())
		}
	}
	if kind == "browse" {
		q.Urgents, q.Importances = backlogFilters(a)
		q.Section = a.Value("--section-id")
		q.Archived = a.Bool("--archived")
		q.IncludeArchived = a.Bool("--include-archived")
		q.OrderBy = a.Value("--order-by")
		q.Query = strings.TrimSpace(a.Value("--query"))
		q.KnownDigest = a.Value("--known-digest")
		q.View = a.Value("--view")
		if q.ChangeType == "backlog" {
			q.Order = "ASC"
		}
		for key, dst := range map[string]*[]string{"--member-ids": &q.MemberIDs, "--status-ids": &q.StatusIDs, "--label-ids": &q.LabelIDs, "--project-ids": &q.ProjectIDs} {
			*dst = []string{}
			if a.HasValue(key) {
				*dst = strings.Split(a.Value(key), ",")
			}
		}
	}
	if len(a.Positionals) == 1 {
		q.ID = a.Positionals[0]
	}
	if a.HasValue("--order") {
		q.Order = strings.ToUpper(a.Value("--order"))
	}
	if a.HasValue("--page") {
		q.Page, _ = strconv.Atoi(a.Value("--page"))
	}
	if a.HasValue("--limit") {
		q.Limit, _ = strconv.Atoi(a.Value("--limit"))
	}
	if !q.Valid() || a.HasValue("--cursor") {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUsage, "조회 범위와 입력을 확인하세요", usage))
	}
	s, e := c.openUserSession(a)
	if e != nil {
		return c.fail(a.JSON, id, userAuthErrorFor(a, e))
	}
	ctx, cancel := context.WithTimeout(context.Background(), a.Timeout)
	defer cancel()
	result, e := s.Inspect(ctx, q)
	if e != nil {
		return c.fail(a.JSON, id, userAuthErrorFor(a, e))
	}
	if kind == "backlog" {
		result, e = linkedBacklog(a, q, result)
		if e != nil {
			return c.fail(a.JSON, id, userAuthErrorFor(a, e))
		}
	}
	if sel.active {
		var data struct{ Backlog json.RawMessage }
		if json.Unmarshal(result, &data) != nil || len(data.Backlog) == 0 {
			return c.fail(true, id, userAuthErrorFor(a, userapi.ErrInvalidResponse))
		}
		return c.selectedRead(contextcli.NewEnvelope(id, map[string]any{}), "backlog", data.Backlog, sel)
	}
	if kind == "priorities" {
		result = countedPage(result, "priorities")
	} else if kind == "browse" && q.Archived {
		result = countedPage(result, "items")
	}
	return c.succeed(a.JSON, contextcli.NewEnvelope(id, result), func(w io.Writer, _ any) {
		var b bytes.Buffer
		_ = json.Indent(&b, result, "", "  ")
		fmt.Fprintln(w, b.String())
	})
}

// Count returned rows without rewriting IDs or rounding large numbers in
// opaque GraphQL results. The service's total refers to all matching rows.
func countedPage(raw json.RawMessage, key string) json.RawMessage {
	var page map[string]json.RawMessage
	var rows []json.RawMessage
	if json.Unmarshal(raw, &page) != nil || json.Unmarshal(page[key], &rows) != nil || rows == nil {
		return raw
	}
	page["count"] = json.RawMessage(strconv.Itoa(len(rows)))
	out, err := json.Marshal(page)
	if err != nil {
		return raw
	}
	return out
}
