package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const jobUsage = "riido job <status|wait|cancel> <JOB-ID> [--timeout 30s] [--json]"

func runJob(c contextIO, raw []string) error {
	id := contextcli.NewRequestID()
	fail := func(e *contextcli.CLIError) error { return c.fail(wantsJSON(raw), id, e) }
	if len(raw) == 0 || isHelpArg(raw[0]) {
		fmt.Fprintln(c.stderr, jobUsage)
		return nil
	}
	action := raw[0]
	spec := contextcli.ArgSpec{MaxPositionals: 1}
	switch action {
	case "cancel":
		spec.Bools = []string{"--dry-run"}
	case "status", "wait":
	default:
		return fail(contextcli.Fail(contextcli.CodeUsage, "대기열 작업 명령을 확인하세요", jobUsage))
	}
	args, argErr := c.parseArgs(raw[1:], spec)
	if argErr != nil {
		return fail(argErr)
	}
	if args.Help {
		fmt.Fprintln(c.stderr, jobUsage)
		return nil
	}
	if len(args.Positionals) != 1 || !userauth.ValidJobID(args.Positionals[0]) {
		return fail(contextcli.Fail(contextcli.CodeUsage, "session push에서 받은 job ID가 필요합니다", jobUsage))
	}
	dry := args.Bool("--dry-run")
	if c.environment().Mode == contextcli.ModeAgent {
		return fail(contextcli.Fail(contextcli.CodeUnsupported, "작업은 사용자 계정으로 조회하고 취소할 때 브라우저에서 승인합니다", "사용자 터미널에서 실행하세요"))
	}
	s, err := c.openUserSession(args)
	if err != nil {
		return fail(userAuthErrorFor(args, err))
	}
	timeout := args.Timeout
	if action == "cancel" && !dry && !args.HasValue("--timeout") {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	job, err := s.Job(ctx, args.Positionals[0], action, dry)
	if err != nil {
		return fail(jobCommandError(args, err))
	}
	data := any(job)
	if dry {
		data = struct {
			userauth.JobStatus
			DryRun bool `json:"dry_run"`
		}{job, true}
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, data), func(w io.Writer, _ any) {
		if dry {
			fmt.Fprint(w, "취소 미리보기 · ")
		}
		fmt.Fprintf(w, "%s · %s", job.ID, job.State)
		if job.Reason != "" {
			fmt.Fprintf(w, " · %s", job.Reason)
		}
		if job.ResultMessageID != "" {
			fmt.Fprintf(w, " · %q", job.ResultMessageID)
		}
		fmt.Fprintln(w)
		if job.UnappliedSummary != "" {
			fmt.Fprintf(w, "반영되지 않은 요약 · %q\n", job.UnappliedSummary)
		}
	})
}

func jobCommandError(args contextcli.Args, err error) *contextcli.CLIError {
	if errors.Is(err, context.DeadlineExceeded) {
		return contextcli.Fail(contextcli.CodeUnavailable, "지정한 시간이 지났습니다", "같은 job ID로 status 또는 wait를 다시 실행하세요")
	}
	if errors.Is(err, userapi.ErrNotFound) {
		return contextcli.Fail(contextcli.CodeNotFound, "이 계정에서 조회할 수 있는 대기열 작업을 찾지 못했습니다", "job ID와 프로필을 확인하세요")
	}
	var remote *userauth.Error
	if errors.As(err, &remote) {
		switch remote.Code {
		case "JOB_ALREADY_STARTED":
			return contextcli.Fail(contextcli.CodeConflict, "반영이 시작됐거나 이미 끝나 취소할 수 없습니다", "job status로 현재 상태를 확인하세요")
		case "JOB_NOT_FOUND":
			return jobCommandError(args, userapi.ErrNotFound)
		case "SESSION_NOT_AUTHORIZED":
			return contextcli.Fail(contextcli.CodePermissionDenied, "현재 계정에 이 대기열 작업을 처리할 권한이 없습니다", "로그인 계정과 작업 권한을 확인하세요")
		case "JOB_UNAVAILABLE", "SESSION_NOT_CONFIRMED", "HTTP_ERROR", "INVALID_RESPONSE":
			return contextcli.Fail(contextcli.CodeUnavailable, "대기열 작업 상태를 확인할 수 없습니다", "같은 job ID로 상태를 다시 확인하세요")
		}
	}
	return userAuthErrorFor(args, err)
}
