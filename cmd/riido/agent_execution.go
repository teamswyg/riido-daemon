package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const agentExecutionUsage = `  riido agents start <AGENT-ID> [--via-comment [--agent-name NAME]] --work <KEY|ID> --workspace <ID> --team-id <ID> --message <TEXT> --idempotency-key <KEY> (--dry-run|--confirm)
  riido agents send|stop <AGENT-ID> --work <KEY|ID> --workspace <ID> --team-id <ID> --thread-id <ID> --assignment-id <ID> --run-id <ID> [--message <TEXT>] --idempotency-key <KEY> (--dry-run|--confirm)
    --via-comment는 공백만 있는 값을 제외한 UTF-8 키 1~128바이트와 멘션을 포함한 HTML 128 KiB까지 지원합니다.
    직접 실행은 영문·숫자·밑줄·점·하이픈 키 1~128바이트와 메시지 16,000바이트까지 지원합니다.
    개인 CLI 전용입니다. send에는 메시지가 필요합니다. stop은 지정한 내 실행만 중지합니다.`

func (c contextIO) runAgentExecution(action string, raw []string) error {
	id := contextcli.NewRequestID()
	fail := func(e *contextcli.CLIError) error { return c.fail(wantsJSON(raw), id, e) }
	args, e := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Values: []string{"--agent-name", "--work", "--team-id", "--thread-id", "--assignment-id", "--run-id", "--message", "--idempotency-key"}, Bools: []string{"--via-comment", "--dry-run", "--confirm"}})
	if e != nil {
		return fail(e)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, agentExecutionUsage)
		return nil
	}
	if c.environment().Mode != contextcli.ModeUser {
		return fail(contextcli.Fail(contextcli.CodeUnsupported, "사용자 터미널에서만 에이전트 실행을 제어할 수 있습니다", "riido agents --help"))
	}
	dry := args.Bool("--dry-run")
	in := userauth.AgentExecution{ViaComment: args.Bool("--via-comment"), AgentName: args.Value("--agent-name"), Action: "agent-" + action, TaskID: args.Value("--work"), TeamID: args.Value("--team-id"), WorkspaceID: args.Workspace, ThreadID: args.Value("--thread-id"), AssignmentID: args.Value("--assignment-id"), RunID: args.Value("--run-id"), Key: args.Value("--idempotency-key"), Message: args.Value("--message")}
	if len(args.Positionals) == 1 {
		in.AgentID = args.Positionals[0]
	}
	if dry == args.Bool("--confirm") || !in.Valid() || args.HasValue("--cursor") || action == "stop" && args.HasValue("--message") {
		return fail(contextcli.Fail(contextcli.CodeUsage, "대상과 요청 키를 지정하고 --dry-run 또는 --confirm 중 하나를 선택하세요", agentExecutionUsage))
	}
	s, err := c.openUserSession(args)
	if err != nil {
		return fail(userAuthErrorFor(args, err))
	}
	if !dry && !args.HasValue("--timeout") {
		args.Timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), args.Timeout)
	defer cancel()
	result, err := s.ExecuteAgent(ctx, in, dry)
	if err != nil {
		return fail(agentExecutionError(args, err))
	}
	return c.succeed(args.JSON, agentExecutionEnvelope(id, result), func(w io.Writer, _ any) {
		run := result.Execution
		if dry {
			fmt.Fprintln(w, "미리보기")
		}
		fmt.Fprintf(w, "%s  workspace %s  team %s  task %s  agent %s\n", action, result.WorkspaceID, result.TeamID, run.TaskID, run.AgentID)
		if result.ViaComment {
			fmt.Fprintf(w, "작업 댓글로 요청 · 표시 이름 %q · 댓글 ID %s\n", result.AgentName, result.CommentID)
		}
		if run.ThreadID != "" {
			fmt.Fprintf(w, "thread %s  assignment %s  run %s  %s\n", run.ThreadID, run.AssignmentID, run.RunID, run.State)
		}
	})
}

func agentExecutionEnvelope(id string, result standalonecli.AgentExecutionResult) contextcli.Envelope {
	env := contextcli.NewEnvelope(id, result)
	if result.PreviewOffline {
		env.Warnings = append(env.Warnings, contextcli.Warning{
			Code:    "AGENT_OFFLINE",
			Message: "에이전트가 오프라인입니다. 에이전트를 실행하는 기기에서 연결을 복구한 뒤 다시 확인하세요.",
		})
	}
	return env
}

func agentExecutionError(args contextcli.Args, err error) *contextcli.CLIError {
	if errors.Is(err, userapi.ErrThreadNotRetained) {
		return contextcli.Fail(contextcli.CodeConflict, "지정한 실행이 종료됐거나 현재 내 실행과 일치하지 않습니다", "riido thread list로 실행 정보를 확인하세요")
	}
	var remote *userauth.Error
	if errors.As(err, &remote) {
		switch remote.Code {
		case "SESSION_CONFLICT", "WORK_CHANGE_CONFLICT":
			return contextcli.Fail(contextcli.CodeConflict, "같은 요청 키로 다른 지시를 보냈거나 실행 상태가 변경됐습니다", "재시도에는 같은 대상·메시지·요청 키를 사용하세요. 새 지시에는 새 키를 쓰고 후속 요청 전에 riido thread list --work <ID> --workspace <ID> --json으로 대화·배정·실행 ID를 확인하세요")
		case "WORK_CHANGE_INVALID":
			return contextcli.Fail(contextcli.CodeUsage, "에이전트 댓글 요청을 확인하세요", "메시지와 요청 키를 확인하세요. 같은 키로 다른 내용을 보낼 수 없습니다")
		case "WORK_CHANGE_RATE_LIMITED":
			return contextcli.Fail(contextcli.CodeRateLimited, "에이전트 댓글 요청이 많습니다", "잠시 후 같은 요청 키로 재시도하세요")
		case "SESSION_NOT_AUTHORIZED", "WORK_CHANGE_DENIED":
			return contextcli.Fail(contextcli.CodePermissionDenied, "에이전트 실행 권한이 필요합니다", "팀 소속과 실행자, 워크스페이스의 에이전트 실행 동의를 확인하세요")
		case "RUN_UNAVAILABLE", "HTTP_ERROR", "INVALID_RESPONSE":
			return contextcli.Fail(contextcli.CodeUnavailable, "실행 결과를 확인할 수 없습니다", "실행 내역을 먼저 확인하세요. 다시 요청할 때는 같은 대상과 메시지, 요청 키를 사용하세요")
		}
	}
	return userCPReadError(args, err)
}
