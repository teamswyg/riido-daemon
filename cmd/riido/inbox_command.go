package main

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func inboxHelp() []subHelp {
	return []subHelp{
		{name: "list", summary: "받은 알림과 관련 작업 링크를 조회합니다.", usage: "riido inbox list --workspace <ID> [--unread] [--page N] [--limit 1..100] [--json]"},
		{name: "mentions", summary: "나를 멘션한 알림을 조회합니다.", usage: "riido inbox mentions --workspace <ID> [--unread] [--page N] [--limit 1..100] [--json]"},
		{name: "subscription", summary: "내 알림 구독 상태를 확인합니다.", usage: "riido inbox subscription <ID> --workspace <ID> --team-id <ID> [--kind work|meeting|comment] [--json]"},
		{name: "subscribe", summary: "대상의 알림을 구독합니다.", usage: "riido inbox subscribe <ID> --workspace <ID> --team-id <ID> [--kind work|meeting|comment] [--json]"},
		{name: "unsubscribe", summary: "대상의 알림 구독을 해제합니다.", usage: "riido inbox unsubscribe <ID> --workspace <ID> --team-id <ID> [--kind work|meeting|comment] [--json]"},
		{name: "read", summary: "내 알림 하나를 읽음으로 표시합니다.", usage: "riido inbox read <NOTIFICATION-ID> --workspace <ID> [--json]"},
	}
}

func runInbox(c contextIO, raw []string) error {
	id := contextcli.NewRequestID()
	if len(raw) == 0 || isHelpArg(raw[0]) {
		for _, s := range inboxHelp() {
			fmt.Fprintln(c.stderr, s.usage)
		}
		if len(raw) == 0 {
			return c.fail(false, id, contextcli.Fail(contextcli.CodeUsage, "받은함 명령을 지정하세요.", "riido inbox --help"))
		}
		return nil
	}
	cmd := raw[0]
	var spec contextcli.ArgSpec
	spec.UseWorkspace = true
	switch cmd {
	case "subscription", "subscribe", "unsubscribe":
		spec.MaxPositionals = 1
		spec.Values = []string{"--kind", "--team-id"}
	case "read":
		spec.MaxPositionals = 1
	case "list", "mentions":
		spec.Values = []string{"--page"}
		spec.AllowLimit = true
		spec.Bools = []string{"--unread"}
	default:
		return c.fail(wantsJSON(raw), id, contextcli.Fail(contextcli.CodeUsage, "지원하지 않는 받은함 명령입니다.", "riido inbox --help"))
	}
	args, e := c.parseArgs(raw[1:], spec)
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if args.Help {
		for _, s := range inboxHelp() {
			if s.name == cmd {
				fmt.Fprintln(c.stderr, s.usage)
			}
		}
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "받은함은 개인 CLI에서만 지원합니다.", "riido inbox --help"))
	}
	if cmd == "subscription" || cmd == "subscribe" || cmd == "unsubscribe" {
		return runInboxSubscription(c, cmd, args, id)
	}
	q := userapi.InboxRequest{Workspace: args.Workspace, Page: 1, Limit: 20, Mentions: cmd == "mentions", Unread: args.Bool("--unread")}
	if args.HasValue("--page") {
		q.Page, _ = strconv.Atoi(args.Value("--page"))
	}
	if args.HasValue("--limit") {
		q.Limit, _ = strconv.Atoi(args.Value("--limit"))
	}
	if !q.Valid() || cmd == "read" && (len(args.Positionals) != 1 || !userapi.ValidThreadReadID(args.Positionals[0])) {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "워크스페이스, 알림 ID와 페이지 범위를 확인하세요.", "riido inbox --help"))
	}
	s, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), userWriteTimeout(args, cmd == "read"))
	defer cancel()
	if cmd == "read" {
		n, err := s.MarkInboxRead(ctx, q.Workspace, args.Positionals[0])
		if err != nil {
			return c.fail(args.JSON, id, userAuthErrorFor(args, err))
		}
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"notification_id": n, "is_read": true}), func(w io.Writer, _ any) { fmt.Fprintf(w, "%s 읽음\n", n) })
	}
	p, err := s.Inbox(ctx, q)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, p), func(w io.Writer, _ any) {
		if len(p.Items) == 0 {
			fmt.Fprintln(w, "표시할 알림이 없습니다.")
		}
		for _, n := range p.Items {
			state := "안 읽음"
			if n.IsRead {
				state = "읽음"
			}
			fmt.Fprintf(w, "%s  %s  %s  %s  %s\n", n.ID, state, localStamp(n.CreatedAt), oneLine(n.Category), oneLine(n.Event))
			if n.WorkPath != nil {
				fmt.Fprintf(w, "  %s  %s\n", oneLine(*n.WorkTitle), *n.WorkPath)
			}
		}
		if p.NextPage != nil {
			fmt.Fprintf(w, "다음 페이지 · --page %d\n", *p.NextPage)
		}
	})
}
