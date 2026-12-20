package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func runThread(c contextIO, raw []string) error {
	requestID := contextcli.NewRequestID()
	if len(raw) == 0 || isHelpArg(raw[0]) {
		printThreadUsage(c.stderr)
		if len(raw) == 0 {
			return c.fail(false, requestID, contextcli.Fail(contextcli.CodeUsage, "thread 하위 명령이 필요합니다", "riido thread --help"))
		}
		return nil
	}
	if raw[0] != "list" && raw[0] != "show" {
		return c.fail(wantsJSON(raw), requestID, contextcli.Fail(contextcli.CodeUsage, "지원하지 않는 thread 하위 명령입니다", "riido thread --help"))
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.runContextRead(agentThreadCall(raw[0]), raw[1:])
	}
	maxPositionals := 0
	if raw[0] == "show" {
		maxPositionals = 1
	}
	args, cliErr := c.parseCPWorkArgs(raw[1:], contextcli.ArgSpec{AllowLimit: true, UseWorkspace: true, MaxPositionals: maxPositionals, Values: []string{"--work", "--page", "--budget"}})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), requestID, cliErr)
	}
	if args.Help {
		printThreadUsage(c.stderr)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUnsupported, "thread 조회는 사용자 모드에서만 지원합니다", "사용자 터미널에서 워크스페이스·작업 ID를 지정하세요"))
	}
	if slices.ContainsFunc([]string{"--page", "--budget"}, args.HasValue) {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUnsupported, "대화 조회는 번호 페이지·budget 옵션을 지원하지 않습니다", "--limit 또는 --cursor를 사용하세요"))
	}
	if len(args.Positionals) != maxPositionals || (maxPositionals == 1 && !userapi.ValidThreadReadID(args.Positionals[0])) {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "워크스페이스·작업 ID와 show의 대화 ID가 필요합니다", "riido thread --help"))
	}
	limit, offset, ok := parseThreadPage(args)
	if !ok {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "대화 페이지 조건을 확인하세요", "--limit 1~100 또는 직전 응답의 --cursor를 사용하세요"))
	}
	work, team, cliErr := userCPWorkTarget(args)
	if cliErr != nil {
		return c.fail(args.JSON, requestID, cliErr)
	}
	session, err := c.openUserSession(args)
	if err != nil {
		return c.fail(args.JSON, requestID, userAuthErrorFor(args, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	var result any
	switch {
	case limit > 0:
		id := ""
		if raw[0] == "show" {
			id = args.Positionals[0]
		}
		result, err = session.ThreadPage(ctx, args.Workspace, work, team, id, userapi.ThreadPage{Limit: limit, Offset: offset, Cursor: args.Cursor})
	case raw[0] == "list":
		result, err = session.Threads(ctx, args.Workspace, work, team)
	default:
		result, err = session.Thread(ctx, args.Workspace, work, args.Positionals[0], team)
	}
	if err != nil && !errors.Is(err, userapi.ErrThreadCursor) {
		return c.fail(args.JSON, requestID, userCPReadError(args, err))
	}
	next, ok := pageHistory(result, offset, limit, args.Cursor)
	if !ok {
		return c.fail(args.JSON, requestID, contextcli.Fail(contextcli.CodeUsage, "대화 범위 또는 앞 페이지가 바뀌었습니다", "첫 페이지부터 다시 조회하세요"))
	}
	env := contextcli.NewEnvelope(requestID, map[string]any{"mode": "user", "live": true, "history": result})
	env.Warnings = append(env.Warnings, contextcli.Warning{Code: "RETAINED_HISTORY", Message: "현재 권한으로 볼 수 있는 서버 보관분입니다. 전체 과거 대화·메시지의 완전성은 보장하지 않습니다"})
	return c.succeed(args.JSON, env, func(w io.Writer, _ any) {
		renderThreads(w, result)
		if next != "" {
			fmt.Fprintln(w, "--cursor", next)
		}
	})
}

func printThreadUsage(w io.Writer) {
	fmt.Fprintln(w, "  riido thread list --work <ID> --workspace <WORKSPACE-ID> [--json]")
	fmt.Fprintln(w, "  riido thread show <THREAD-ID> --work <ID> --workspace <WORKSPACE-ID> [--json]")
	fmt.Fprintln(w, "    User work keys: --work <RIID-1234> with --workspace <WORKSPACE-ID> and/or --team-id <TEAM-ID>; configured scope defaults supported. Both scopes intersect. ID calls require workspace and ignore configured team.")
	fmt.Fprintln(w, "    User mode uses a fresh task-scoped ticket; agent mode uses the active run and current requester access. Visible server-retained history, not all-time history. User: [--limit 1..100] [--cursor <nextCursor>] over the retained response. 16 MiB unpaged response limit. Paged reads stream messages with separate 16 MiB limits for metadata, each message and the page.")
}

func renderThreads(w io.Writer, result any) {
	fmt.Fprintln(w, "현재 권한으로 볼 수 있는 서버 보관 대화입니다. 전체 과거 기록은 보장하지 않습니다.")
	switch value := result.(type) {
	case *userapi.ThreadList:
		for _, thread := range value.Threads {
			fmt.Fprintf(w, "  대화 %q (conversation=%q, agent=%q, run=%q, 상태=%q, 메시지=%d)\n", thread.ThreadID, thread.ConversationID, thread.AgentID, thread.RunID, thread.WorkStatus, thread.MessageCount)
		}
		if len(value.Threads) == 0 {
			fmt.Fprintln(w, "  현재 보관분에서 볼 수 있는 대화가 없습니다.")
		}
	case *userapi.ThreadShow:
		fmt.Fprintf(w, "대화 %q (conversation=%q, agent=%q, run=%q)\n", value.Thread.ThreadID, value.Thread.ConversationID, value.Thread.AgentID, value.Thread.RunID)
		for _, message := range value.Thread.Messages {
			fmt.Fprintf(w, "  %q %q: body=%q result=%q display=%q\n", message.Role, message.MessageID, message.Body, message.ResultMessage, message.DisplayMessage)
		}
	}
}

func parseThreadPage(a contextcli.Args) (int, int, bool) {
	if !a.HasValue("--limit") && !a.HasValue("--cursor") {
		return 0, 0, true
	}
	limit := 50
	if a.HasValue("--limit") {
		limit, _ = strconv.Atoi(a.Value("--limit"))
	}
	if limit < 1 || limit > 100 {
		return 0, 0, false
	}
	if !a.HasValue("--cursor") {
		return limit, 0, true
	}
	prefix, digest, ok := strings.Cut(a.Cursor, ".")
	n, err := strconv.Atoi(prefix)
	return limit, n, ok && err == nil && n > 0 && n <= 1<<24 && len(digest) == 32
}

func historyPage[T any](h *userapi.RetainedHistory, thread string, items *[]T, offset, limit int, cursor string) (string, bool) {
	if offset < 0 || offset > len(*items) {
		return "", false
	}
	token := func(n int) string {
		b, err := json.Marshal([]any{h.WorkspaceID, h.TaskID, thread, (*items)[:n]})
		if err != nil {
			return ""
		}
		sum := sha256.Sum256(b)
		return fmt.Sprintf("%d.%x", n, sum[:16])
	}
	if offset > 0 && (cursor == "" || token(offset) != cursor) {
		return "", false
	}
	end := min(len(*items), offset+limit)
	if end < len(*items) {
		h.NextCursor = token(end)
		if h.NextCursor == "" {
			return "", false
		}
	}
	h.ProjectionComplete = offset == 0 && end == len(*items)
	*items = (*items)[offset:end]
	return h.NextCursor, true
}

func pageHistory(result any, offset, limit int, cursor string) (string, bool) {
	if limit == 0 {
		return "", true
	}
	switch v := result.(type) {
	case *userapi.ThreadList:
		return historyPage(&v.RetainedHistory, "", &v.Threads, offset, limit, cursor)
	case *userapi.ThreadShow:
		return v.NextCursor, true
	}
	return "", false
}
