package main

import (
	"context"
	"fmt"
	"io"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func runInboxSubscription(c contextIO, cmd string, args contextcli.Args, id string) error {
	kind := args.Value("--kind")
	if kind == "" {
		kind = "work"
	}
	target := userapi.SubscriptionTarget{Workspace: args.Workspace, Team: args.Value("--team-id"), Kind: kind}
	if len(args.Positionals) == 1 {
		target.ID = args.Positionals[0]
	}
	if !target.Valid() {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "워크스페이스, 팀과 구독 대상 ID를 확인하세요.", "riido inbox "+cmd+" --help"))
	}
	s, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), userWriteTimeout(args, cmd != "subscription"))
	defer cancel()
	var desired *bool
	if cmd != "subscription" {
		v := cmd == "subscribe"
		desired = &v
	}
	subscribed, err := s.Subscription(ctx, target, desired)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"kind": kind, "id": target.ID, "subscribed": subscribed}), func(w io.Writer, _ any) {
		state := "구독 안 함"
		if subscribed {
			state = "구독 중"
		}
		fmt.Fprintf(w, "%s %s\n", target.ID, state)
	})
}
