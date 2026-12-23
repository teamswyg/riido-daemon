package main

import (
	"context"
	"strconv"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (c contextIO) runUserMeeting(raw []string) error {
	requestID := contextcli.NewRequestID()
	args, cliErr := c.parseArgs(raw, contextcli.ArgSpec{MaxPositionals: 1, UseWorkspace: true, Values: []string{"--team-id", "--include-body", "--view"}, AllowLimit: true})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), requestID, cliErr)
	}
	if args.Help {
		printMeetingUsage(c.stderr)
		return nil
	}
	q, cliErr := userMeetingArguments(args)
	if cliErr != nil {
		return c.fail(args.JSON, requestID, cliErr)
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	if args.Value("--view") == "compact" && args.HasValue("--workspace") {
		// The compact meeting query is team-scoped. Validate the explicit
		// workspace against the same meeting before returning its content.
		if _, e := session.MeetingLinks(ctx, userapi.MeetingLinksRequest{WorkspaceID: args.Workspace, TeamID: q.TeamID, MeetingID: q.MeetingID, Page: 1, Limit: 1}); e != nil {
			return c.fail(args.JSON, requestID, userAuthErrorFor(args, e))
		}
	}
	meeting, err := session.Meeting(ctx, q)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	if args.Value("--view") == "full" {
		links := []userapi.MeetingLink{}
		for p := 1; ; p++ {
			part, e := session.MeetingLinks(ctx, userapi.MeetingLinksRequest{WorkspaceID: args.Workspace, TeamID: q.TeamID, MeetingID: q.MeetingID, Page: p, Limit: 100}, p == 1)
			if e != nil {
				return c.fail(args.JSON, requestID, userAuthErrorFor(args, e))
			}
			if p == 1 {
				meeting.LinkedComponents = part.Linked
				meeting.IsOnline = part.Online
				if part.DocumentID != nil {
					meeting.Document = &userapi.MeetingDocument{ID: *part.DocumentID, TiptapDocumentID: part.TiptapDocumentID}
				}
				meeting.Description = part.Description
				if !q.OmitBody {
					// Preserve cursor-based reads for partial bodies. Never expose a
					// truncated document as a complete provider snapshot.
					if b := meeting.Body; meeting.Document != nil && b != nil && b.Complete != nil && *b.Complete && (b.Status == "available" || b.Status == "empty") {
						meeting.Document.Content = &b.Content
					}
				}
			}
			links = append(links, part.Items...)
			if part.NextPage == nil {
				break
			}
		}
		meeting.WebLinks = &links
		sub, e := session.Subscription(ctx, userapi.SubscriptionTarget{Workspace: args.Workspace, Team: q.TeamID, ID: q.MeetingID, Kind: "meeting"}, nil)
		if e != nil {
			return c.fail(args.JSON, requestID, userAuthErrorFor(args, e))
		}
		meeting.NotificationSubscribed = &sub
	}
	if q.OmitBody {
		meeting.OmitBody()
	} else if args.Value("--view") == "compact" && !args.HasValue("--include-body") {
		meeting.Body = nil
		meeting.ContentPage = nil
		meeting.AlternateBody = nil
		meeting.DescriptionBody = nil
	}
	meeting.ApplyDocumentComparison()
	env := contextcli.NewEnvelope(requestID, map[string]any{"mode": "user", "live": true, "meeting": meeting})
	if meeting.Status == "partial" {
		env.Warnings = append(env.Warnings, contextcli.Warning{Code: "CONTEXT_INCOMPLETE", Message: "미팅에 이어 읽을 내용 또는 조회하지 못한 자료가 있습니다. 본문·보드 페이지와 자료 상태를 확인하세요"})
	}
	if meetingHasDeferredContent(meeting) {
		env.Warnings = append(env.Warnings, deferredContentWarning())
	}
	return c.succeed(args.JSON, env, meetingView(c.stdout, meeting))
}

func userMeetingArguments(args contextcli.Args) (userapi.MeetingReadRequest, *contextcli.CLIError) {
	q := userapi.MeetingReadRequest{OmitBody: args.Value("--include-body") == "false", BoardCursor: args.Cursor, BoardLimit: 100}
	bad := func() (userapi.MeetingReadRequest, *contextcli.CLIError) {
		return userapi.MeetingReadRequest{}, contextcli.Fail(contextcli.CodeUsage, "미팅 ID, 팀 ID, 보기 옵션과 페이지를 확인하세요. full에는 워크스페이스가 필요합니다", "riido meeting get <ID> --team-id <TEAM-ID> [--cursor CURSOR] [--limit 1..200]")
	}
	if len(args.Positionals) != 1 || !validBodyView(args) || args.Value("--view") == "full" && args.Workspace == "" {
		return bad()
	}
	if args.HasValue("--workspace") && args.Value("--view") != "full" && args.Value("--view") != "compact" {
		return userapi.MeetingReadRequest{}, contextcli.Fail(contextcli.CodeUnsupported, "미팅 조회에는 실제 팀 ID를 지정하세요", "--workspace 대신 --team-id를 사용하세요")
	}
	var err *contextcli.CLIError
	q.MeetingID, err = userCommentID(args.Positionals[0])
	if err != nil {
		return userapi.MeetingReadRequest{}, err
	}
	q.TeamID, err = userCommentID(args.Value("--team-id"))
	if err != nil {
		return userapi.MeetingReadRequest{}, err
	}
	if args.HasValue("--cursor") && strings.TrimSpace(q.BoardCursor) == "" {
		return bad()
	}
	if args.HasValue("--limit") {
		n, e := strconv.ParseInt(args.Value("--limit"), 10, 32)
		if e != nil {
			return bad()
		}
		q.BoardLimit = int(n)
	}
	if !q.Valid() {
		return bad()
	}
	return q, nil
}

func validBodyView(a contextcli.Args) bool {
	return validReadView(a) && (!a.HasValue("--include-body") || a.Value("--include-body") == "true" || a.Value("--include-body") == "false")
}
