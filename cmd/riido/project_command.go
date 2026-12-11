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

func projectEditUsage(kind string) string {
	start := ""
	if kind == "project" {
		start = " [--start-date YYYY-MM-DD|--clear-start-date]"
	}
	return "riido " + kind + " edit <ID> --workspace <ID> --expected-updated-at <TIME> [--title <TEXT>]" + start + " [--end-date YYYY-MM-DD|--clear-end-date] [--timezone <ZONE>] [--dry-run|--confirm --idempotency-key <KEY>]"
}

func runProjectManagement(c contextIO, kind string, raw []string) error {
	id := contextcli.NewRequestID()
	usage := projectCreateUsage(kind) + "\n" + projectEditUsage(kind)
	if len(raw) == 0 || raw[0] != "create" && raw[0] != "edit" {
		if len(raw) == 1 && (raw[0] == "--help" || raw[0] == "-h") {
			fmt.Fprintln(c.stdout, usage)
			return nil
		}
		return c.fail(wantsJSON(raw), id, contextcli.Fail(contextcli.CodeUsage, "사용할 명령을 확인하세요.", usage))
	}
	edit := raw[0] == "edit"
	spec := contextcli.ArgSpec{UseWorkspace: true, Values: []string{"--title", "--idempotency-key"}, Bools: []string{"--dry-run", "--confirm"}}
	usage = projectCreateUsage(kind)
	if edit {
		usage = projectEditUsage(kind)
		spec.MaxPositionals, spec.AllowHyphenID = 1, true
		spec.Values = append(spec.Values, "--expected-updated-at", "--end-date", "--timezone")
		spec.Bools = append(spec.Bools, "--clear-end-date")
		if kind == "project" {
			spec.Values = append(spec.Values, "--start-date")
			spec.Bools = append(spec.Bools, "--clear-start-date")
		}
	} else if kind == "milestone" {
		spec.Values = append(spec.Values, "--project-id")
	}
	spec.UniqueValues = spec.Values
	args, e := c.parseArgs(raw[1:], spec)
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if args.Help {
		fmt.Fprintln(c.stdout, usage)
		if edit {
			fmt.Fprintf(c.stdout, "수정 시각 확인 · riido work options %ss --workspace <ID> --with-updated-at\n", kind)
		}
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "프로젝트와 목표는 개인 CLI에서 관리할 수 있습니다.", usage))
	}
	q := userauth.ProjectChange{WorkspaceID: args.Workspace, Kind: kind, Action: "CREATE", Key: args.Value("--idempotency-key")}
	if args.HasValue("--title") {
		title := args.Value("--title")
		q.Title = &title
	}
	if args.HasValue("--project-id") {
		parent := args.Value("--project-id")
		q.ProjectID = &parent
	}
	if edit {
		q.Action = "UPDATE"
		if len(args.Positionals) == 1 {
			q.ComponentID = &args.Positionals[0]
		}
		q.ExpectedUpdatedAt = args.Value("--expected-updated-at")
		var dates userauth.WorkFields
		if err := parseWorkDates(args, &dates); err != nil {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, err.Error(), usage))
		}
		q.StartDate, q.EndDate, q.ClearStartDate, q.ClearEndDate = dates.StartDate, dates.EndDate, dates.ClearStartDate, dates.ClearEndDate
	}
	confirm := args.Bool("--confirm")
	if !q.Valid() || confirm && (args.Bool("--dry-run") || q.Key == "") {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "워크스페이스, 변경할 내용과 실행 옵션을 확인하세요.", usage))
	}
	if !confirm {
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"mode": "user", "completed": false, "change": q}), func(w io.Writer, _ any) {
			label := "프로젝트"
			if kind == "milestone" {
				label = "목표"
			}
			if edit {
				fmt.Fprintf(w, "%s 수정 미리보기 · %s\n마지막 수정 시각 %s\n", label, *q.ComponentID, q.ExpectedUpdatedAt)
			} else {
				fmt.Fprintf(w, "%s 생성 미리보기\n", label)
			}
			fmt.Fprintf(w, "워크스페이스 %s\n", q.WorkspaceID)
			if q.Title != nil {
				fmt.Fprintf(w, "제목 %q\n", *q.Title)
			}
			for _, date := range []struct {
				label, flag string
				clear       bool
			}{{"시작일", "--start-date", q.ClearStartDate}, {"마감일", "--end-date", q.ClearEndDate}} {
				if date.clear {
					fmt.Fprintf(w, "%s 해제\n", date.label)
				} else if args.HasValue(date.flag) {
					fmt.Fprintf(w, "%s %s\n", date.label, args.Value(date.flag))
				}
			}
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
