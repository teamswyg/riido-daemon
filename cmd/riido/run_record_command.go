package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const runRecordUsage = "riido run <step start|step done|brief get|brief put> [제목] --work <KEY|ID> --workspace <ID> --thread-id <ID> [--lease-id <ID> --idempotency-key <KEY>] [--if-version <N> --entries <JSON>] [--dry-run] [--json]"

func printRunRecordUsage(w io.Writer) {
	fmt.Fprintln(w, runRecordUsage)
	fmt.Fprintln(w, "step start와 step done에는 동일한 제목을 지정합니다. 쓰기마다 --lease-id와 --idempotency-key가 필요합니다.")
	fmt.Fprintln(w, `brief put 예시 입력: --if-version 0 --entries '[{"kind":"decision","source_id":"MESSAGE_ID","text":"승인한 결정"}]'`)
	fmt.Fprintln(w, "brief get에서 현재 버전을 확인하세요. kind는 decision 또는 inference입니다. 빈 배열은 요약을 비웁니다.")
}

func runRecordCommand(c contextIO, raw []string) error {
	id := contextcli.NewRequestID()
	fail := func(e *contextcli.CLIError) error { return c.fail(wantsJSON(raw), id, e) }
	if len(raw) == 0 || isHelpArg(raw[0]) || len(raw) == 2 && isHelpArg(raw[1]) && (raw[0] == "step" || raw[0] == "brief") {
		printRunRecordUsage(c.stderr)
		return nil
	}
	if len(raw) < 2 {
		return fail(contextcli.Fail(contextcli.CodeUsage, "실행 기록의 명령을 선택하세요", runRecordUsage))
	}
	action := "run-" + raw[0] + "-" + raw[1]
	spec := contextcli.ArgSpec{UseWorkspace: true, Values: []string{"--work", "--thread-id"}}
	write := action != "run-brief-get"
	if write {
		spec.Values = append(spec.Values, "--lease-id", "--idempotency-key")
		spec.Bools = []string{"--dry-run"}
	}
	switch action {
	case "run-step-start", "run-step-done":
		spec.MaxPositionals = 1
	case "run-brief-put":
		spec.Values = append(spec.Values, "--if-version", "--entries")
	case "run-brief-get":
	default:
		return fail(contextcli.Fail(contextcli.CodeUsage, "지원하는 실행 기록 명령을 확인하세요", runRecordUsage))
	}
	args, e := c.parseCPWorkArgs(raw[2:], spec)
	if e != nil {
		return fail(e)
	}
	if args.Help {
		printRunRecordUsage(c.stderr)
		return nil
	}
	dry := args.Bool("--dry-run")
	if c.environment().Mode == contextcli.ModeAgent || (write && !dry && args.NoInput) {
		return fail(contextcli.Fail(contextcli.CodeUnsupported, "실행 기록은 사용자 계정에서 읽고, 변경할 때 브라우저 승인이 필요합니다", runRecordUsage))
	}
	target, team, e := userCPWorkTarget(args)
	if e != nil {
		return fail(e)
	}
	in := userauth.RunInput{}
	if len(args.Positionals) > 0 {
		in.Title = args.Positionals[0]
	}
	if action == "run-brief-put" {
		v, err := strconv.Atoi(args.Value("--if-version"))
		dec := json.NewDecoder(strings.NewReader(args.Value("--entries")))
		dec.DisallowUnknownFields()
		var extra any
		if err != nil || v < 0 || dec.Decode(&in.Entries) != nil || in.Entries == nil || dec.Decode(&extra) != io.EOF {
			return fail(contextcli.Fail(contextcli.CodeUsage, "마지막으로 읽은 버전과 출처별 JSON 배열이 필요합니다", runRecordUsage))
		}
		in.IfVersion = &v
	}
	thread, key, lease := args.Value("--thread-id"), args.Value("--idempotency-key"), args.Value("--lease-id")
	if thread == "" || write && (!userauth.ValidSessionWriteOperation("heartbeat", key, lease) || (strings.HasPrefix(action, "run-step-") && strings.TrimSpace(in.Title) == "")) {
		return fail(contextcli.Fail(contextcli.CodeUsage, "대상 스레드와 쓰기 입력을 확인하세요", runRecordUsage))
	}
	s, err := c.openUserSession(args)
	if err != nil {
		return fail(userAuthError(err))
	}
	duration := args.Timeout
	if write && !dry && !args.HasValue("--timeout") {
		duration = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), duration)
	defer cancel()
	result, err := s.RunRecord(ctx, args.Workspace, target, team, thread, action, key, lease, in, dry)
	if errors.Is(err, userauth.ErrBriefVersion) {
		why := contextcli.Fail(contextcli.CodeConflict, "저장된 요약이 바뀌었습니다", "현재 버전과 내용을 합친 뒤 새 키로 요청하세요")
		if args.JSON {
			env := contextcli.FailureEnvelope(id, why)
			env.Data = result
			if err := writeEnvelope(c.stdout, env); err != nil {
				return err
			}
			return reportedExit{code: why.ExitCode()}
		}
		printRunRecord(c.stdout, result.Record)
		return fail(why)
	}
	if err != nil {
		if errors.Is(err, userapi.ErrNotFound) {
			return fail(contextcli.Fail(contextcli.CodeNotFound, "이 계정에서 조회할 수 있는 실행을 찾지 못했습니다", "작업과 스레드 ID를 확인하세요"))
		}
		var remote *userauth.Error
		if errors.As(err, &remote) {
			switch remote.Code {
			case "LEASE_LOST":
				return fail(contextcli.Fail(contextcli.CodeLeaseLost, "이 실행을 변경할 수 있는 lease가 만료됐거나 소유자가 다릅니다", "현재 스레드에서 claim한 lease ID를 확인하세요"))
			case "SESSION_CONFLICT":
				return fail(contextcli.Fail(contextcli.CodeConflict, "단계 상태나 중복 방지 키가 기존 요청과 충돌합니다", "riido run brief get으로 현재 단계와 요약을 확인하세요"))
			case "SESSION_NOT_AUTHORIZED":
				return fail(contextcli.Fail(contextcli.CodePermissionDenied, "현재 계정에 실행 기록을 처리할 권한이 없습니다", "로그인 계정과 작업 권한을 확인하세요"))
			case "RUN_UNAVAILABLE", "INVALID_RESPONSE", "HTTP_ERROR":
				return fail(contextcli.Fail(contextcli.CodeUnavailable, "실행 기록을 확인할 수 없습니다", "같은 요청과 중복 방지 키로 재시도하세요"))
			}
		}
		return fail(userAuthError(err))
	}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, result), func(w io.Writer, _ any) {
		if result.DryRun {
			fmt.Fprintln(w, "미리보기")
		}
		printRunRecord(w, result.Record)
	})
}

func printRunRecord(w io.Writer, v userauth.RunView) {
	fmt.Fprintf(w, "실행 %s · 요약 버전 %d\n", v.RunID, v.Version)
	for _, step := range v.Steps {
		state := "진행 중"
		if step.State == "done" {
			state = "완료"
		}
		fmt.Fprintf(w, "%s · %q\n", state, step.Title)
	}
	for _, entry := range v.Entries {
		kind := "결정"
		if entry.Kind == "inference" {
			kind = "추정"
		}
		fmt.Fprintf(w, "%s · %q · 출처 %s\n", kind, entry.Text, entry.SourceID)
	}
	for _, source := range v.Stale {
		fmt.Fprintf(w, "출처 변경 또는 삭제 · %s\n", source)
	}
}
