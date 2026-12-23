package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const workBatchUsage = "riido work batch <start|done|archive|restore|update> [--add-member NAME]... [--remove-member NAME]... [--member-ids IDs] [--add-label NAME]... [--remove-label NAME]... [--label-ids IDs] [--priority-id ID --priority-score 0..5] --targets <KEY,KEY,...> --workspace <ID> --team-id <ID> --idempotency-key <KEY> (--dry-run | --confirm <HASH>) [--json]"

func (c contextIO) runWorkBatch(raw []string) error {
	id := contextcli.NewRequestID()
	a, e := c.parseArgs(raw, batchArgSpec())
	if e != nil {
		return c.fail(wantsJSON(raw), id, e)
	}
	if a.Help {
		fmt.Fprintln(c.stderr, workBatchUsage)
		return nil
	}
	if c.environment().Mode != contextcli.ModeUser {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "일괄 변경은 개인 CLI에서 실행하세요", workBatchUsage))
	}
	q, valid := parseWorkBatch(a)
	if !valid {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUsage, fmt.Sprintf("작업 1~%d개와 요청 키를 지정하고 미리보기 또는 확인을 선택하세요", standalonecli.MaxWorkBatchSize), workBatchUsage))
	}
	seen := make(map[string]bool)
	for i, target := range q.Targets {
		if seen[target] {
			result := standalonecli.WorkBatchResult{WorkspaceID: q.WorkspaceID, TeamID: q.TeamID, Action: q.Action, Count: len(q.Targets), DryRun: a.Bool("--dry-run")}
			for j, ref := range q.Targets {
				item := standalonecli.WorkBatchItem{Key: ref, Action: q.Action, Status: "not_attempted"}
				if i == j {
					item.Status, item.Code = "failed", "DUPLICATE_TARGET"
				}
				result.Items = append(result.Items, item)
			}
			return c.batchFailure(id, a, result, userapi.ErrInvalidRequest)
		}
		seen[target] = true
	}
	s, err := c.openUserSession(a)
	if err != nil {
		return c.fail(a.JSON, id, userAuthErrorFor(a, err))
	}
	if !a.HasValue("--timeout") {
		a.Timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), a.Timeout)
	defer cancel()
	result, err := s.WorkBatch(ctx, q, a.Value("--confirm"))
	if err == nil {
		return c.succeed(a.JSON, contextcli.NewEnvelope(id, result), func(w io.Writer, _ any) { printWorkBatch(w, a, result) })
	}
	return c.batchFailure(id, a, result, err)
}

func (c contextIO) batchFailure(id string, a contextcli.Args, result standalonecli.WorkBatchResult, err error) error {
	var selection *standalonecli.WorkOptionError
	if errors.As(err, &selection) {
		return c.fail(a.JSON, id, workSelectionError(selection, a.Workspace, a.Value("--team-id")))
	}
	if len(result.Items) == 0 && errors.Is(err, userapi.ErrConflict) {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeConflict, "일괄 변경 대상이나 버전이 미리보기와 다릅니다", "같은 요청 키로 --dry-run을 다시 실행하세요"))
	}
	if len(result.Items) == 0 {
		return c.fail(a.JSON, id, userCPReadError(a, err))
	}
	reason := userCPReadError(a, err)
	for i, item := range result.Items {
		if item.Status == "blocked" {
			reason = contextcli.Fail(contextcli.CodeUsage, "일괄 변경할 수 없는 대상이 있습니다", "항목별 code와 현재 상태를 확인하고 해당 항목을 제외하세요")
			break
		}
		if item.Code == "PREFLIGHT_FAILED" || item.Code == "DUPLICATE_TARGET" {
			if item.Code == "DUPLICATE_TARGET" {
				reason = contextcli.Fail(contextcli.CodeUsage, "같은 작업을 두 번 지정했습니다", "중복 대상을 제거하고 --dry-run을 다시 실행하세요")
			} else {
				result.Items[i].Code = string(reason.Code)
			}
			break
		}
	}
	if errors.Is(err, standalonecli.ErrWriteRefreshRequired) {
		reason = contextcli.Fail(contextcli.CodeAuthRequired, "쓰기 인증이 중단되어 일괄 변경을 멈췄습니다", "같은 대상과 요청 키로 --dry-run을 다시 실행하고 새 확인 값을 사용하세요. 이미 저장한 항목은 건너뜁니다")
	}
	if errors.Is(err, standalonecli.ErrBatchIncomplete) {
		reason = contextcli.Fail(contextcli.CodeIncomplete, "일부 작업을 저장하지 못했거나 결과를 확인할 수 없습니다", "항목별 code와 work receipt로 저장 결과를 확인하고 같은 대상과 요청 키로 --dry-run을 다시 실행하세요. 저장된 항목은 건너뜁니다.")
		reason.NoRetry = true
	}
	if a.JSON {
		env := contextcli.FailureEnvelope(id, reason)
		env.Data = result
		if err := writeEnvelope(c.stdout, env); err != nil {
			return err
		}
		return reportedExit{code: reason.ExitCode()}
	}
	printWorkBatch(c.stdout, a, result)
	return c.fail(false, id, reason)
}

func parseWorkBatch(a contextcli.Args) (standalonecli.WorkBatchRequest, bool) {
	q := standalonecli.WorkBatchRequest{WorkspaceID: a.Workspace, TeamID: a.Value("--team-id"), Key: a.Value("--idempotency-key"), Targets: strings.Split(a.Value("--targets"), ",")}
	if len(a.Positionals) != 1 || a.HasValue("--cursor") || a.Bool("--dry-run") == a.HasValue("--confirm") || !workChangeID.MatchString(q.WorkspaceID) || !workChangeID.MatchString(q.TeamID) || !workRequestKey.MatchString(q.Key) || len(q.Targets) > standalonecli.MaxWorkBatchSize {
		return q, false
	}
	switch workCommand(a.Positionals[0]) {
	case workCommandStart, workCommandDone, workCommandArchive, workCommandRestore, workCommandUpdate:
		q.Action = strings.ToUpper(a.Positionals[0])
	default:
		return q, false
	}
	if err := readWorkAttributes(a, &q.Changes); err != nil {
		return q, false
	}
	if repeatedDelta(a) {
		q.Deltas = standalonecli.BatchDeltas{
			AddMembers: a.Repeated["--add-member"], RemoveMembers: a.Repeated["--remove-member"],
			AddLabels: a.Repeated["--add-label"], RemoveLabels: a.Repeated["--remove-label"],
		}
		for _, choices := range [][]string{q.Deltas.AddMembers, q.Deltas.RemoveMembers, q.Deltas.AddLabels, q.Deltas.RemoveLabels} {
			for _, v := range choices {
				if !validWorkSelector(v) {
					return q, false
				}
			}
		}
		q.Changes.AddMember, q.Changes.RemoveMember = nil, nil
		q.Changes.AddLabel, q.Changes.RemoveLabel = nil, nil
		if !q.Deltas.Valid(q.Changes) {
			return q, false
		}
	}
	if (q.Action == "UPDATE") != (q.Changes.HasAssignments() || q.Changes.PriorityID != nil || !q.Deltas.Empty()) {
		return q, false
	}
	if a.HasValue("--confirm") {
		v := a.Value("--confirm")
		b, err := hex.DecodeString(v)
		if err != nil || len(b) != 32 || hex.EncodeToString(b) != v {
			return q, false
		}
	}
	for _, v := range q.Targets {
		if ref, e := contextcli.ParseWorkspaceWorkRef(v); e != nil || ref.Value != v {
			return q, false
		}
	}
	return q, true
}

func printWorkBatch(w io.Writer, args contextcli.Args, result standalonecli.WorkBatchResult) {
	fmt.Fprintf(w, "%s · 워크스페이스 %s · 팀 %s · 작업 %d개\n", result.Action, result.WorkspaceID, result.TeamID, result.Count)
	if result.Changes != nil {
		b, err := json.Marshal(result.Changes)
		if err != nil {
			fmt.Fprintln(w, "변경 내용을 표시할 수 없습니다.")
			return
		}
		fmt.Fprintln(w, cliui.Safe(string(b)))
	}
	for _, v := range result.Items {
		fmt.Fprintf(w, "%s  %s  %s  %s\n", cliui.Safe(v.Key), cliui.Safe(v.ID), v.Status, cliui.Safe(v.Code))
		if v.Status == "unconfirmed" {
			fmt.Fprintln(w, workReceiptFollowUp(args, result.WorkspaceID, result.TeamID, v.RequestKey))
		}
	}
	if result.DryRun && result.Confirmation != "" {
		fmt.Fprintf(w, "같은 입력에서 --dry-run을 --confirm %s 로 바꾸면 실행합니다. 취소하려면 여기서 종료하세요.\n", result.Confirmation)
	}
}

func batchArgSpec() contextcli.ArgSpec {
	repeat := []string{"--add-member", "--remove-member", "--add-label", "--remove-label"}
	unique := []string{"--targets", "--team-id", "--idempotency-key", "--confirm", "--member-ids", "--label-ids", "--priority-id", "--priority-score"}
	return contextcli.ArgSpec{UseWorkspace: true, MaxPositionals: 1, Values: append(unique, repeat...), RepeatValues: repeat, UniqueValues: unique, Bools: []string{"--dry-run"}}
}
