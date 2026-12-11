package main

import (
	"context"
	"fmt"
	"io"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func projectCreateUsage(kind string) string {
	parent := ""
	if kind == "milestone" {
		parent = " [--project-id <ID>]"
	}
	return "riido " + kind + " create --workspace <ID> --title <TEXT>" + parent + " [--dry-run|--confirm --idempotency-key <KEY>]"
}

func runProjectManagement(c contextIO, kind string, raw []string) error {
	id := contextcli.NewRequestID()
	usage := projectCreateUsage(kind)
	if len(raw) == 0 || raw[0] != "create" {
		if len(raw) == 1 && (raw[0] == "--help" || raw[0] == "-h") {
			fmt.Fprintln(c.stdout, usage)
			return nil
		}
		return c.fail(wantsJSON(raw), id, contextcli.Fail(contextcli.CodeUsage, "사용할 명령을 확인하세요.", usage))
	}
	values := []string{"--title", "--idempotency-key"}
	if kind == "milestone" {
		values = append(values, "--project-id")
	}
	args, e := c.parseArgs(raw[1:], contextcli.ArgSpec{UseWorkspace: true, Values: values, Bools: []string{"--dry-run", "--confirm"}})
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if args.Help {
		fmt.Fprintln(c.stdout, usage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "프로젝트와 목표는 개인 CLI에서 관리할 수 있습니다.", usage))
	}
	q := userauth.ProjectChange{WorkspaceID: args.Workspace, Kind: kind, Action: "CREATE", Title: args.Value("--title"), Key: args.Value("--idempotency-key")}
	if args.HasValue("--project-id") {
		p := args.Value("--project-id")
		q.ProjectID = &p
	}
	confirm := args.Bool("--confirm")
	if !q.Valid() || confirm && (args.Bool("--dry-run") || q.Key == "") {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "워크스페이스, 제목과 실행 옵션을 확인하세요.", usage))
	}
	if !confirm {
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"mode": "user", "completed": false, "change": q}), func(w io.Writer, _ any) {
			label := "프로젝트"
			if kind == "milestone" {
				label = "목표"
			}
			fmt.Fprintf(w, "%s 생성 미리보기 · %q\n워크스페이스 %s\n", label, q.Title, q.WorkspaceID)
			if q.ProjectID != nil {
				fmt.Fprintf(w, "상위 프로젝트 %s\n", *q.ProjectID)
			}
			fmt.Fprintln(w, "저장하려면 --confirm --idempotency-key <KEY>를 지정하세요.")
		})
	}
	s, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	saved, err := s.ChangeProject(ctx, q)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"mode": "user", "completed": true, "kind": kind, "id": saved}), func(w io.Writer, _ any) { fmt.Fprintf(w, "저장 완료 · %s\n", saved) })
}
