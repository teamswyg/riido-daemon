package main

import (
	"context"
	"fmt"
	"io"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const workReceiptUsage = "riido work receipt --workspace <ID> --team-id <ID> --idempotency-key <KEY> [--json]"

func (c contextIO) runWorkReceipt(raw []string) error {
	id := contextcli.NewRequestID()
	a, cliErr := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, Values: []string{"--team-id", "--idempotency-key"}})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), id, cliErr)
	}
	if a.Help {
		fmt.Fprintln(c.stderr, workReceiptUsage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "개인 CLI로 작업 저장 결과를 확인하세요.", workReceiptUsage))
	}
	team, key := a.Value("--team-id"), a.Value("--idempotency-key")
	if !userapi.ValidThreadReadID(a.Workspace) || !userapi.ValidThreadReadID(team) || !workRequestKey.MatchString(key) {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUsage, "원래 요청의 워크스페이스와 팀, 중복 방지 키를 확인하세요.", workReceiptUsage))
	}
	svc, err := c.openUserSession(a)
	if err != nil {
		return c.fail(a.JSON, id, userAuthError(err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), a.Timeout)
	defer cancel()
	receipt, err := svc.WorkReceipt(ctx, a.Workspace, team, key)
	if err != nil {
		return c.fail(a.JSON, id, userAuthError(err))
	}
	return c.succeed(a.JSON, contextcli.NewEnvelope(id, receipt), func(w io.Writer, _ any) {
		if !receipt.Found {
			fmt.Fprintln(w, "저장 기록을 아직 확인할 수 없습니다. 재시도하려면 같은 입력과 요청 키를 사용하세요.")
			return
		}
		fmt.Fprintf(w, "저장 확인  %s\n", receipt.WorkID)
	})
}
