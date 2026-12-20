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
	"browse":            "riido work browse --workspace <ID> --type task|subtask|project|milestone|backlog [--team-id ID] [--section-id ID] [--archived] [--query TITLE] [--member-ids IDs] [--label-ids IDs] [--project-ids IDs] [--status-ids IDs] [--order-by FIELD] [--order asc|desc] [--page N] [--limit 1..100] [--view compact|full] [--known-digest DIGEST] [--json]",
	"priorities":        "riido work priorities <ID> --workspace <ID> [--team-id <ID>] [--json]",
	"changes":           "riido work changes --workspace <ID> --team-id <ID> [--type deleted|period_changed] [--start-date DATE] [--end-date DATE] [--order asc|desc] [--page N] [--limit 1..100] [--json]",
	"workspace-members": "riido work options workspace-members --workspace <ID> [--json]",
	"backlog":           "riido backlog get <ID> --workspace <ID> --team-id <ID> [--json]",
}

func (c contextIO) runInspect(kind string, raw []string) error {
	id := contextcli.NewRequestID()
	spec := contextcli.ArgSpec{UseWorkspace: true}
	if kind != "workspace-members" {
		spec.Values = []string{"--team-id"}
	}
	if kind == "priorities" || kind == "backlog" {
		spec.MaxPositionals = 1
	}
	if kind == "browse" {
		spec.AllowLimit = true
		spec.Values = append(spec.Values, "--page", "--type", "--section-id", "--query", "--member-ids", "--label-ids", "--project-ids", "--status-ids", "--order-by", "--order", "--view", "--known-digest")
		spec.Bools = []string{"--archived"}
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
	if kind == "browse" {
		q.Section = a.Value("--section-id")
		q.Archived = a.Bool("--archived")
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
	return c.succeed(a.JSON, contextcli.NewEnvelope(id, result), func(w io.Writer, _ any) {
		var b bytes.Buffer
		_ = json.Indent(&b, result, "", "  ")
		fmt.Fprintln(w, b.String())
	})
}
