package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const (
	workTemplatesUsage   = "riido work templates --workspace <ID> --team-id <ID> [--json]"
	workTemplateGetUsage = "riido work template get <ID> --workspace <ID> --team-id <ID> [--json]"
)

func (c contextIO) runWorkTemplates(sub workCommand, raw []string) error {
	id := contextcli.NewRequestID()
	usage := workTemplatesUsage
	get := sub == "template"
	if get {
		usage = workTemplateGetUsage
	}
	args, e := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, AllowHyphenID: get, MaxPositionals: 2, Values: []string{"--team-id"}, UniqueValues: []string{"--team-id"}})
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, usage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "팀 문서 템플릿은 개인 CLI에서 조회할 수 있습니다", usage))
	}
	q := userapi.WorkTemplatesRequest{WorkspaceID: args.Workspace, TeamID: args.Value("--team-id")}
	if get && len(args.Positionals) == 2 && args.Positionals[0] == "get" {
		q.TemplateID = args.Positionals[1]
	}
	if !q.Valid() || get && q.TemplateID == "" || !get && len(args.Positionals) != 0 {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "워크스페이스와 팀, 템플릿 ID를 확인하세요", usage))
	}
	s, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	items, err := s.WorkTemplates(ctx, q)
	bodyUnavailable := get && errors.Is(err, userapi.ErrConflict)
	if bodyUnavailable {
		// Confirm the template is still visible before returning metadata without a preview.
		list, listErr := s.WorkTemplates(ctx, userapi.WorkTemplatesRequest{WorkspaceID: q.WorkspaceID, TeamID: q.TeamID})
		if listErr != nil {
			return c.fail(args.JSON, id, userAuthErrorFor(args, listErr))
		}
		for _, item := range list {
			if item.ID == q.TemplateID {
				item.Content, item.Format = nil, ""
				items, err = []userapi.WorkTemplate{item}, nil
				break
			}
		}
		if err != nil {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeConflict, "템플릿을 찾을 수 없습니다", "팀의 템플릿 목록에서 현재 ID를 확인하세요"))
		}
	}
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	result := map[string]any{"mode": "user", "workspace_id": q.WorkspaceID, "team_id": q.TeamID}
	if get {
		result["template"] = items[0]
	} else {
		result["templates"] = items
	}
	env := contextcli.NewEnvelope(id, result)
	if bodyUnavailable {
		result["bodyStatus"] = "unavailable"
		env.Warnings = append(env.Warnings, contextcli.Warning{
			Code:    "TEMPLATE_BODY_UNAVAILABLE",
			Message: "템플릿 본문을 불러올 수 없어 기본 정보만 표시합니다. Riido에서 본문을 확인한 뒤 다시 시도하세요.",
		})
	}
	return c.succeed(args.JSON, env, func(w io.Writer, _ any) {
		if len(items) == 0 {
			fmt.Fprintln(w, "이 팀에 문서 템플릿이 없습니다.")
			return
		}
		for i, item := range items {
			if i > 0 {
				fmt.Fprintln(w)
			}
			writeWorkTemplateInfo(w, item)
			if get && !bodyUnavailable {
				fmt.Fprintln(w, templatePreview(item.Content))
			}
		}
	})
}

func writeWorkTemplateInfo(w io.Writer, item userapi.WorkTemplate) {
	value := func(v *string) string {
		if v == nil || strings.TrimSpace(*v) == "" {
			return "정보 없음"
		}
		return oneLine(*v)
	}
	person := func(name, id *string) string {
		if id == nil {
			return value(name)
		}
		return value(name) + " (" + value(id) + ")"
	}
	category := oneLine(item.CategoryName)
	if item.CategoryIsDefault {
		category += " [기본]"
	}
	fmt.Fprintf(w, "%s  (%s)\n", oneLine(item.Name), oneLine(item.ID))
	fmt.Fprintf(w, "  카테고리  %s (%s)  순서 %d\n", category, oneLine(item.CategoryID), item.CategoryOrder)
	fmt.Fprintf(w, "  카테고리 생성일  %s  수정일  %s\n", localStamp(item.CategoryCreatedAt), localStamp(item.CategoryUpdatedAt))
	fmt.Fprintf(w, "  생성자  %s  생성일  %s\n", person(item.CreatedBy, item.CreatedByID), localStamp(item.CreatedAt))
	fmt.Fprintf(w, "  수정자  %s  수정일  %s\n", person(item.LastUpdatedBy, item.LastUpdatedByID), localStamp(item.UpdatedAt))
	fmt.Fprintf(w, "  문서 ID  %s  템플릿 순서 %d\n", value(item.DocumentID), item.TemplateOrder)
	if item.TemplateContext != "" {
		fmt.Fprintln(w, "  설명  "+oneLine(item.TemplateContext))
	}
}

// Render a human preview only. Creation uses the ID and never round-trips this text.
func templatePreview(raw json.RawMessage) string {
	var root map[string]any
	if json.Unmarshal(raw, &root) != nil {
		return ""
	}
	var out strings.Builder
	var render func(map[string]any, int)
	render = func(node map[string]any, depth int) {
		if depth > 128 {
			return
		}
		attrs, _ := node["attrs"].(map[string]any)
		kind, _ := node["type"].(string)
		switch kind {
		case "text":
			txt, _ := node["text"].(string)
			out.WriteString(txt)
		case "mention", "riidoMention", "userMention":
			for _, key := range []string{"label", "nickname", "name", "mentionId", "id"} {
				if v, ok := attrs[key].(string); ok && v != "" {
					out.WriteString("@" + v)
					break
				}
			}
		case "hardBreak":
			out.WriteByte('\n')
		case "listItem":
			out.WriteString("- ")
		case "taskItem":
			if attrs["checked"] == true {
				out.WriteString("[x] ")
			} else {
				out.WriteString("[ ] ")
			}
		}
		children, _ := node["content"].([]any)
		for _, child := range children {
			item, _ := child.(map[string]any)
			render(item, depth+1)
		}
		if kind == "paragraph" || kind == "heading" || kind == "codeBlock" {
			out.WriteByte('\n')
		}
	}
	render(root, 0)
	lines := strings.Split(out.String(), "\n")
	for i, s := range lines {
		lines[i] = oneLine(s)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
