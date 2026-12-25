package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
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
		return c.fail(a.JSON, id, userAuthErrorFor(a, err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), a.Timeout)
	defer cancel()
	result, err := svc.Billing(ctx, a.Workspace, page, !a.NoInput && !a.JSON)
	if err != nil {
		return c.fail(a.JSON, id, userAuthErrorFor(a, err))
	}
	return c.succeed(a.JSON, contextcli.NewEnvelope(id, result), func(w io.Writer, _ any) { printBilling(w, result) })
}

func printBilling(w io.Writer, b standalonecli.BillingResult) {
	fmt.Fprintf(w, "워크스페이스  %s\n", b.WorkspaceID)
	if b.DomesticOnly {
		fmt.Fprintln(w, "이 서버는 국내 청구 내역만 제공합니다. 해외 결제는 청구 내역 화면에서 확인하세요.")
	}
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
		if b.International != nil || b.DomesticOnly {
			printBillingDate(w, "현재 결제 기간 종료", sub.EndDate)
		} else {
			printBillingDate(w, "구독 종료", sub.EndDate)
		}
		printBillingDate(w, "다음 갱신", sub.NextRenewalDate)
	} else {
		fmt.Fprintln(w, "활성 구독 없음")
	}
	if b.International != nil {
		printInternationalBilling(w, b.International)
	} else if inv := b.LatestInvoice; inv != nil {
		fmt.Fprintf(w, "최근 청구  %s · %d %s\n", inv.Status, inv.Amount, inv.Currency)
		printBillingDate(w, "청구일", inv.CreatedAt)
		if inv.CancelledAmount != nil && *inv.CancelledAmount > 0 {
			fmt.Fprintf(w, "결제 취소  %d %s\n", *inv.CancelledAmount, inv.Currency)
		}
	} else if b.DomesticOnly {
		fmt.Fprintln(w, "최근 국내 청구 내역 없음")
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
		fmt.Fprintf(w, "%s  %s\n", label, localTime(*date).Format(localStampLayout))
	}
}

func printInternationalBilling(w io.Writer, b *userapi.InternationalBilling) {
	status := map[string]string{"active": "이용 중", "cancelled": "해지 신청", "paused": "일시 정지", "past_due": "결제 지연", "unpaid": "미납", "expired": "기간 만료", "unknown": "확인 필요"}
	fmt.Fprintf(w, "해외 구독 상태 %s\n", status[b.SubscriptionStatus])
	switch b.InvoiceState {
	case "available":
		inv := b.LatestInvoice
		cents, _ := strconv.ParseUint(inv.AmountMinor, 10, 53) // Validated by the billing reader.
		label := map[string]string{"paid": "결제 완료", "pending": "결제 대기", "refunded": "환불 완료", "partial_refund": "부분 환불", "void": "결제 취소"}
		fmt.Fprintf(w, "최근 청구 %s · %d.%02d USD\n", label[inv.Status], cents/100, cents%100)
		printBillingDate(w, "청구일", &inv.CreatedAt)
	case "empty":
		fmt.Fprintln(w, "최근 해외 청구 내역 없음")
	default:
		fmt.Fprintln(w, "해외 청구 내역을 조회하지 못했습니다. 청구 내역 화면에서 확인하세요.")
	}
}
