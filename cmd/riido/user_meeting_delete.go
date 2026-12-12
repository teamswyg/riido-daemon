package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const meetingDeleteUsage = "riido meeting delete <MEETING-ID> --workspace <ID> --team-id <ID> [--dry-run | --confirm --expected-updated-at <RFC3339> --idempotency-key <KEY>] [--json]"

func (c contextIO) runMeetingDelete(raw []string) error {
	id := contextcli.NewRequestID()
	args, e := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Values: []string{"--team-id", "--expected-updated-at", "--idempotency-key"}, Bools: []string{"--dry-run", "--confirm"}})
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, meetingDeleteUsage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "미팅 휴지통 이동은 개인 CLI에서 지원합니다", meetingDeleteUsage))
	}
	if len(args.Positionals) != 1 || !userapi.ValidThreadReadID(args.Positionals[0]) || args.Workspace == "" || args.Value("--team-id") == "" {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "미팅과 워크스페이스, 팀을 지정하세요", meetingDeleteUsage))
	}
	m := args.Positionals[0]
	confirm := args.Bool("--confirm")
	expected := args.Value("--expected-updated-at")
	key := args.Value("--idempotency-key")
	if confirm {
		if _, err := time.Parse(time.RFC3339Nano, expected); err != nil || key == "" || len(key) > 128 || args.Bool("--dry-run") {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "미리보기의 수정 시각과 재시도 키를 지정하세요", meetingDeleteUsage))
		}
	} else if key != "" || expected != "" {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "휴지통으로 옮기려면 --confirm을 지정하세요", meetingDeleteUsage))
	}
	s, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), userWriteTimeout(args, confirm))
	defer cancel()
	if !confirm {
		p, err := s.TeamMeetings(ctx, userapi.TeamMeetingRequest{WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), MeetingID: &m, Page: 1, Limit: 1})
		if err != nil {
			return c.fail(args.JSON, id, userAuthErrorFor(args, err))
		}
		if len(p.Items) != 1 || p.Items[0].ID != m {
			return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "지정한 팀에서 해당 미팅을 찾지 못했습니다", meetingDeleteUsage))
		}
		item := p.Items[0]
		if _, err = time.Parse(time.RFC3339Nano, item.UpdatedAt); err != nil {
			return c.fail(args.JSON, id, userAuthErrorFor(args, userapi.ErrInvalidResponse))
		}
		return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"meeting": item, "completed": false}), func(w io.Writer, _ any) {
			fmt.Fprintf(w, "휴지통으로 옮길 미팅 · %s (%s)\n확인한 미팅을 옮기려면 --confirm --expected-updated-at %s --idempotency-key <KEY>를 사용하세요.\n", oneLine(item.Title), oneLine(m), item.UpdatedAt)
		})
	}
	saved, err := s.TrashMeeting(ctx, userauth.MeetingTrash{WorkspaceID: args.Workspace, TeamID: args.Value("--team-id"), MeetingID: m, ExpectedUpdatedAt: expected, Key: key})
	if err != nil {
		return c.fail(args.JSON, id, userAuthErrorFor(args, err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, map[string]any{"meeting_id": saved, "completed": true}), func(w io.Writer, _ any) {
		fmt.Fprintf(w, "미팅 %s을 휴지통으로 옮겼습니다.\n", oneLine(saved))
	})
}
