package main

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const deletionPreviewUsage = "riido work delete-preview <작업-번호|휴지통-항목-ID> --workspace <ID> [--page N] [--limit 1..100] [--version <VERSION>] [--json]"

func (c contextIO) runDeletionPreview(raw []string) error {
	requestID := contextcli.NewRequestID()
	args, err := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, AllowLimit: true, Values: []string{"--page", "--version"}})
	if err != nil {
		return c.fail(wantsJSON(raw), requestID, err)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, deletionPreviewUsage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUnsupported, "영구 삭제 대상 확인은 개인 CLI에서 사용할 수 있습니다", deletionPreviewUsage))
	}
	return c.showDeletionPreview(args, requestID)
}

func (c contextIO) showDeletionPreview(args contextcli.Args, requestID string) error {
	fail := func(message string) error {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, message, deletionPreviewUsage))
	}
	if !workChangeID.MatchString(args.Workspace) || len(args.Positionals) != 1 || !workChangeID.MatchString(args.Positionals[0]) {
		return fail("워크스페이스와 대상 ID를 확인하세요")
	}
	page := userapi.ActivityPagination{Page: "1", Limit: "20"}
	if args.HasValue("--page") {
		page.Page = args.Value("--page")
	}
	if args.HasValue("--limit") {
		page.Limit = args.Value("--limit")
	}
	v := args.Value("--version")
	if args.HasValue("--version") && !validDeletionVersion(v) {
		return fail("work delete-preview에서 받은 버전을 그대로 입력하세요")
	}
	if !page.Valid() || args.HasValue("--cursor") || page.Page != "1" && v == "" {
		return fail("페이지와 조회 버전을 확인하세요")
	}
	session, e := c.openUserSession(args)
	if e != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, e))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	preview := session.PermanentDeletionPreview
	key := ""
	if userapi.TrashWorkKey.MatchString(args.Positionals[0]) {
		key = args.Positionals[0]
		preview = session.TrashWorkKeyPreview
	}
	p, e := preview(ctx, args.Workspace, args.Positionals[0], page, v)
	if e != nil {
		return c.fail(args.JSON, requestID, deletionError(args, e))
	}
	view := struct {
		WorkspaceID  string `json:"workspaceId"`
		RequestedKey string `json:"requestedKey,omitempty"`
		*userapi.DeletionPreview
	}{args.Workspace, key, p}
	return c.succeed(args.JSON, contextcli.NewEnvelope(requestID, view), func(w io.Writer, _ any) {
		if key != "" {
			fmt.Fprintf(w, "작업 번호 %s · ID %s\n", key, cliui.Safe(p.TargetID))
		}
		fmt.Fprintf(w, "영구 삭제 대상 %d개 · 휴지통 밖 항목 %d개\n", p.Total, p.OutsideTrash)
		for _, item := range p.Items {
			status := "휴지통"
			if !item.InTrash {
				status = "휴지통 밖"
			}
			fmt.Fprintf(w, "%s  %s  %s  %s\n", cliui.Safe(item.ID), cliui.Safe(item.Kind), cliui.Safe(item.Title), status)
		}
		if p.OutsideTrash > 0 {
			fmt.Fprintln(w, "휴지통 밖 하위 항목을 먼저 정리한 뒤 다시 확인하세요.")
		} else {
			fmt.Fprintln(w, "영구 삭제 승인", deletionFollowUp(args, p.TargetID, p.Version, false))
		}
		n, _ := strconv.Atoi(page.Page)
		limit, _ := strconv.Atoi(page.Limit)
		if n*limit < p.Total {
			fmt.Fprintf(w, "다음 페이지  --page %d --limit %d --version %s\n", n+1, limit, p.Version)
		}
	})
}
