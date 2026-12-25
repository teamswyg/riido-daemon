package main

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func documentHelp() []subHelp {
	return []subHelp{
		{name: "edit", summary: "미팅, 백로그 또는 검토 전 대기 항목의 본문을 바꿉니다.", usage: "riido document edit (<DOCUMENT-ID> | --resource-id <ID>) --kind backlog|intake|meeting --workspace <ID> --team-id <ID> --expected-revision <SHA256> [--input-format markdown|html] [--return-content true|false] (--description <TEXT> | --file <PATH> | --clear) [--dry-run | --confirm --idempotency-key <KEY>] [--json]"},
		{name: "restore", summary: "지정한 버전으로 본문을 복원하고 새 이력을 남깁니다.", usage: "riido document restore <DOCUMENT-ID> --kind component|backlog|intake|meeting --workspace <ID> --team-id <ID> --expected-revision <SHA256> --version-id <ID> [--dry-run | --confirm --idempotency-key <KEY>] [--json]"},
		{name: "get", summary: "현재 본문, 문서 ID와 수정 버전을 조회합니다.", usage: "riido document get <RESOURCE-ID> [--representation html|readonly_markdown] --kind component|backlog|intake|meeting (--team-id <ID> | --workspace <ID> for project/milestone) [--json]"},
		{name: "history", summary: "문서의 저장 이력을 최신순으로 조회합니다.", usage: "riido document history <DOCUMENT-ID> --workspace <ID> --team-id <ID> [--page N] [--limit 1..100] [--json]"},
		{name: "version", summary: "선택한 저장 버전의 본문을 확인합니다.", usage: "riido document version <DOCUMENT-ID> --workspace <ID> --team-id <ID> --version-id <ID> [--json]"},
	}
}

func runDocument(c contextIO, raw []string) error {
	id := contextcli.NewRequestID()
	if len(raw) == 0 || isHelpArg(raw[0]) {
		for _, entry := range documentHelp() {
			fmt.Fprintln(c.stderr, entry.usage)
		}
		if len(raw) == 0 {
			return c.fail(false, id, contextcli.Fail(contextcli.CodeUsage, "document 하위 명령을 지정하세요.", "riido document --help"))
		}
		return nil
	}
	cmd, tail := raw[0], raw[1:]
	var usage string
	for _, entry := range documentHelp() {
		if cmd == entry.name {
			usage = entry.usage
		}
	}
	if cmd == "edit" || cmd == "restore" {
		return c.runDocumentChange(cmd, tail, usage)
	}
	spec := contextcli.ArgSpec{MaxPositionals: 1, AllowHyphenID: true, Values: []string{"--team-id"}, UseWorkspace: cmd != "get"}
	switch cmd {
	case "get":
		spec.Values = append(spec.Values, "--kind", "--representation")
	case "history":
		spec.Values = append(spec.Values, "--page")
		spec.AllowLimit = true
	case "version":
		spec.Values = append(spec.Values, "--version-id")
	default:
		return c.fail(wantsJSON(tail), id, contextcli.Fail(contextcli.CodeUsage, "지원하지 않는 문서 명령입니다.", "riido document --help"))
	}
	args, e := c.parseArgs(tail, spec)
	if e != nil {
		return c.fail(wantsJSON(tail), id, e)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, usage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "문서 이력은 개인 CLI에서만 지원합니다.", usage))
	}
	bad := func() error {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "문서 유형과 대상 ID, 팀, 버전 또는 페이지 범위를 확인하세요.", usage))
	}
	central := cmd == "get" && args.Value("--kind") == "component" && args.HasValue("--workspace") && !args.HasValue("--team-id") && userapi.ValidThreadReadID(args.Workspace)
	if len(args.Positionals) != 1 || !userapi.ValidThreadReadID(args.Positionals[0]) || !central && !userapi.ValidThreadReadID(args.Value("--team-id")) {
		return bad()
	}
	q := userapi.DocumentHistoryRequest{Workspace: args.Workspace, Team: args.Value("--team-id"), Document: args.Positionals[0], Page: 1, Limit: 20}
	kind := args.Value("--kind")
	if cmd == "get" {
		if kind != "component" && kind != "intake" && kind != "backlog" && kind != "meeting" {
			return bad()
		}
	} else {
		if cmd == "version" {
			q.Version = args.Value("--version-id")
			q.Limit = 1
			if q.Version == "" {
				return bad()
			}
		}
		if args.HasValue("--page") {
			q.Page, _ = strconv.Atoi(args.Value("--page"))
		}
		if args.HasValue("--limit") {
			q.Limit, _ = strconv.Atoi(args.Value("--limit"))
		}
		if !q.Valid() {
			return bad()
		}
	}
	svc, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	if cmd == "get" {
		representation := args.Value("--representation")
		if representation != "" && representation != "html" && representation != "readonly_markdown" {
			return bad()
		}
		var body userapi.DocumentBody
		if q.Team == "" {
			body, err = svc.WorkspaceDocumentBody(ctx, q.Workspace, q.Document, representation)
		} else {
			body, err = svc.DocumentBody(ctx, q.Team, kind, q.Document, representation)
		}
		if err != nil {
			return c.fail(args.JSON, id, userAuthErrorFor(args, err))
		}
		var data any = body
		if representation == "readonly_markdown" {
			data = struct {
				userapi.DocumentBody
				ReadonlyContent string `json:"readonly_content"`
				Editable        bool   `json:"editable"`
				EditNote        string `json:"edit_note"`
			}{body, *body.Content, false, "읽기 전용 마크다운입니다. 편집 전에 document get --representation html로 원문과 리비전을 다시 확인하세요."}
		}
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, data), func(w io.Writer, _ any) {
			fmt.Fprintf(w, "문서 %s\n수정 버전 %s\n%s\n", body.DocumentID, body.Revision, oneLine(*body.Content))
		})
	}
	page, err := svc.DocumentHistory(ctx, q)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"mode": "user", "document_id": q.Document, "versions": page.Items, "next_page": page.NextPage}), func(w io.Writer, _ any) {
		if len(page.Items) == 0 {
			fmt.Fprintln(w, "저장된 버전이 없습니다.")
		}
		for _, v := range page.Items {
			fmt.Fprintf(w, "#%d  %s  %s\n", v.VersionNumber, v.ID, localStamp(v.CreatedAt))
			if v.HTML != nil {
				fmt.Fprintln(w, oneLine(*v.HTML))
			}
		}
		if page.NextPage != nil {
			fmt.Fprintf(w, "다음 페이지 --page %d\n", *page.NextPage)
		}
	})
}
