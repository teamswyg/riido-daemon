package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

const billingUsage = "riido workspace billing --workspace <ID> [--open plans|billing] [--json]"

func runWorkspaceBilling(c contextIO, raw []string) error {
	id := contextcli.NewRequestID()
	a, cliErr := c.parseArgs(raw, contextcli.ArgSpec{UseWorkspace: true, Values: []string{"--open"}})
	if cliErr != nil {
		return c.fail(wantsJSON(raw), id, cliErr)
	}
	if a.Help {
		fmt.Fprintln(c.stderr, billingUsage)
		return nil
	}
	if c.environment().Mode == contextcli.ModeAgent {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "워크스페이스 관리자 계정으로 개인 CLI를 사용하세요.", billingUsage))
	}
	page := a.Value("--open")
	if !userapi.ValidThreadReadID(a.Workspace) || a.HasValue("--open") && page != "plans" && page != "billing" {
		return c.fail(a.JSON, id, contextcli.Fail(contextcli.CodeUsage, "워크스페이스와 열려는 설정을 확인하세요.", billingUsage))
	}
	svc, err := c.openUserSession(a)
	if err != nil {
		return c.fail(a.JSON, id, userAuthError(err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), a.Timeout)
	defer cancel()
	result, err := svc.Billing(ctx, a.Workspace, page, !a.NoInput && !a.JSON)
	if err != nil {
		return c.fail(a.JSON, id, userAuthError(err))
	}
	return c.succeed(a.JSON, contextcli.NewEnvelope(id, result), func(w io.Writer, _ any) { printBilling(w, result) })
}

func printBilling(w io.Writer, b standalonecli.BillingResult) {
	fmt.Fprintf(w, "워크스페이스  %s\n", b.WorkspaceID)
	if sub := b.Subscription; sub != nil {
		fmt.Fprintf(w, "요금제  %s", sub.Plan)
		if sub.Trial {
			fmt.Fprint(w, " (체험 중)")
		}
		fmt.Fprintln(w)
		if sub.NextPlan != "" {
			fmt.Fprintf(w, "다음 요금제  %s\n", sub.NextPlan)
		}
		printBillingDate(w, "해지 신청", sub.CancelledAt)
		printBillingDate(w, "구독 종료", sub.EndDate)
		printBillingDate(w, "다음 갱신", sub.NextRenewalDate)
	} else {
		fmt.Fprintln(w, "활성 구독 없음")
	}
	if inv := b.LatestInvoice; inv != nil {
		fmt.Fprintf(w, "최근 청구  %s · %d %s\n", inv.Status, inv.Amount, inv.Currency)
		printBillingDate(w, "청구일", inv.CreatedAt)
		if inv.CancelledAmount != nil && *inv.CancelledAmount > 0 {
			fmt.Fprintf(w, "결제 취소  %d %s\n", *inv.CancelledAmount, inv.Currency)
		}
	} else {
		fmt.Fprintln(w, "최근 청구 내역 없음")
	}
	for _, row := range b.Upcoming {
		fmt.Fprintf(w, "예상 청구액  %d %s\n", row.Total, row.Currency)
		printBillingDate(w, "청구 예정일", row.Date)
	}
	if len(b.Upcoming) == 0 {
		fmt.Fprintln(w, "예상 금액은 청구 설정에서 확인하세요.")
	}
	fmt.Fprintf(w, "요금제 변경·해지  %s\n청구 내역  %s\n", b.PlansURL, b.BillingURL)
}

func printBillingDate(w io.Writer, label string, date *time.Time) {
	if date != nil {
		fmt.Fprintf(w, "%s  %s\n", label, date.Format(time.RFC3339))
	}
}
