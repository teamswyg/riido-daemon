package main

import (
	"cmp"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

type usageSummary struct {
	usageGroup
	ApprovalTrackedCalls int         `json:"approval_tracked_calls"`
	ProtectedCalls       int         `json:"protected_calls"`
	BrowserHandoffs      uint64      `json:"browser_handoffs"`
	DesktopHandoffs      uint64      `json:"desktop_handoffs"`
	DecisionHandoffs     uint64      `json:"decision_handoffs"`
	Calls                int         `json:"calls"`
	Success              int         `json:"success"`
	SuccessPercent       float64     `json:"success_percent"`
	AverageMillis        float64     `json:"average_ms"`
	ExitCounts           map[int]int `json:"exit_counts"`
	AuthRequired         int         `json:"auth_required"`
	AccessReused         int         `json:"access_reused"`
	ApprovalReused       int         `json:"approval_reused"`
	NewApproval          int         `json:"new_approval"`
	Refreshed            int         `json:"refreshed"`
	Logins               int         `json:"logins"`
	Reauthenticated      int         `json:"reauthenticated"`
}

func summarizeUsage(events []usageEvent) []usageSummary {
	groups := make(map[usageGroup]*usageSummary)
	for _, e := range events {
		if e.Invocation == "" {
			e.Invocation = "legacy"
		}
		g := groups[e.usageGroup]
		if g == nil {
			g = &usageSummary{usageGroup: e.usageGroup, ExitCounts: make(map[int]int)}
			groups[e.usageGroup] = g
		}
		g.Calls++
		if e.ApprovalTracking && e.Mode == contextcli.ModeUser {
			g.ApprovalTrackedCalls++
			if e.ProtectedRequest {
				g.ProtectedCalls++
			}
			g.BrowserHandoffs += uint64(e.BrowserHandoffs)
			g.DesktopHandoffs += uint64(e.DesktopHandoffs)
			g.DecisionHandoffs += uint64(e.DecisionHandoffs)
		}
		g.ExitCounts[e.Exit]++
		g.AverageMillis += float64(e.Millis)
		if e.Exit == 0 {
			g.Success++
		}
		if e.Exit == int(contextcli.ExitAuthRequired) {
			g.AuthRequired++
		}
		if e.ApprovalReused {
			g.ApprovalReused++
		}
		if e.NewApproval {
			g.NewApproval++
		}
		if e.Refreshed {
			g.Refreshed++
		}
		if e.Login {
			g.Logins++
		}
		if e.Reauthenticated {
			g.Reauthenticated++
		}
		if e.AccessReused {
			g.AccessReused++
		}
	}
	out := make([]usageSummary, 0, len(groups))
	for _, g := range groups {
		g.AverageMillis /= float64(g.Calls)
		g.SuccessPercent = 100 * float64(g.Success) / float64(g.Calls)
		out = append(out, *g)
	}
	slices.SortFunc(out, func(a, b usageSummary) int {
		return cmp.Or(cmp.Compare(a.Command, b.Command), cmp.Compare(a.Mode, b.Mode), cmp.Compare(a.Version, b.Version), cmp.Compare(a.OS, b.OS), cmp.Compare(a.Invocation, b.Invocation))
	})
	return out
}

func (c contextIO) usageReport(args contextcli.Args, id string, mode contextcli.Mode) error {
	if mode != contextcli.ModeUser {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnsupported, "진단 기록은 개인 CLI에서 조회하세요", "riido doctor --help"))
	}
	query := args.Value("--request-id")
	dir := c.getenv(diagnosticsEnv)
	if !args.Bool("--usage") || args.Bool("--check-api") || (args.HasValue("--request-id") && !usageIDPattern.MatchString(query)) || !filepath.IsAbs(dir) {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUsage, "진단 폴더의 절대 경로와 조회 옵션을 확인하세요", "RIIDO_CLI_DIAGNOSTICS_DIR을 지정한 후 riido doctor --usage [--request-id <ID>]를 실행하세요"))
	}
	events, err := readUsage(dir, time.Now().UTC(), query)
	if err != nil {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeUnavailable, "진단 기록을 읽을 수 없습니다", "진단 폴더와 파일 접근 권한을 확인하세요"))
	}
	if query != "" && len(events) == 0 {
		return c.fail(args.JSON, id, contextcli.Fail(contextcli.CodeNotFound, "최근 7일의 진단 기록에 해당 요청이 없습니다", "요청 ID와 진단 폴더를 확인하세요"))
	}
	data := struct {
		Days    int            `json:"days"`
		Request string         `json:"request_id,omitempty"`
		Groups  []usageSummary `json:"groups"`
	}{usageDays, query, summarizeUsage(events)}
	return c.succeed(args.JSON, contextcli.NewEnvelope(id, data), func(w io.Writer, _ any) {
		if len(data.Groups) == 0 {
			fmt.Fprintln(w, "최근 7일간 기록된 명령이 없습니다.")
		}
		for _, g := range data.Groups {
			label := "일반 호출"
			switch g.Invocation {
			case "legacy":
				label = "이전 기록"
			case "dry_run":
				label = "미리보기"
			}
			fmt.Fprintf(w, "%s  [%s]  %s  %s  %s  성공 %d/%d (%.1f%%)  평균 %.1fms  인증 필요 %d  재로그인 %d  새 동의 %d  동의 재사용 %d  갱신 %d\n", g.Command, label, g.Mode, g.OS, g.Version, g.Success, g.Calls, g.SuccessPercent, g.AverageMillis, g.AuthRequired, g.Reauthenticated, g.NewApproval, g.ApprovalReused, g.Refreshed)
			if g.Mode == contextcli.ModeUser {
				if g.ApprovalTrackedCalls == 0 {
					fmt.Fprintln(w, "  승인 요청 유형을 기록하지 않은 버전입니다.")
				} else {
					fmt.Fprintf(w, "  승인 유형 집계 %d/%d건 · 기기 보호 작업을 요청한 명령 %d건 · 인증 전달 브라우저 %d회, Desktop %d회 · 건별 승인 전달 %d회\n", g.ApprovalTrackedCalls, g.Calls, g.ProtectedCalls, g.BrowserHandoffs, g.DesktopHandoffs, g.DecisionHandoffs)
				}
			}
		}
	})
}
