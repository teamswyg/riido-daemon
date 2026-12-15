package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

func TestUsageSeparatesHandoffsFromCompletedApprovals(t *testing.T) {
	// A user may cancel after the handoff, or be unable to open a browser.
	// Previously both commands appeared as AUTH_REQUIRED with no new approval.
	dir := t.TempDir()
	now := time.Now().UTC()
	path := filepath.Join(dir, "riido-cli-usage-v1")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	base := `{"command":"work create","os":"darwin","mode":"user","version":"dev","invocation":"command","duration_ms":10`
	data := strings.Join([]string{
		base + `,"exit":3,"request_id":"cli_0123456789abcdef","approval_tracking":true,"protected_request":true,"browser_handoffs":2}`,
		base + `,"exit":3,"approval_tracking":true}`,
		base + `,"exit":0,"approval_tracking":true,"approval_reused":true}`,
		base + `,"exit":0,"approval_tracking":true,"new_approval":true,"browser_handoffs":1,"protected_request":true}`,
		base + `,"exit":0}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(path, now.Format(time.DateOnly)+".jsonl"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		id                                                           string
		calls, tracked, protected, browser, needed, approved, reused int
	}{
		{"", 5, 4, 2, 3, 2, 1, 1},
		{"cli_0123456789abcdef", 1, 1, 1, 2, 1, 0, 0},
	} {
		events, err := readUsage(dir, now, q.id)
		if err != nil {
			t.Fatal(err)
		}
		summary := summarizeUsage(events)
		if len(summary) != 1 {
			t.Fatal(summary)
		}
		raw, err := json.Marshal(summary[0])
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]int{"calls": q.calls, "approval_tracked_calls": q.tracked, "protected_calls": q.protected, "browser_handoffs": q.browser, "desktop_handoffs": 0, "decision_handoffs": 0, "auth_required": q.needed, "new_approval": q.approved, "approval_reused": q.reused} {
			if fields[key] != float64(want) {
				t.Errorf("%s %s = %v, want %d", q.id, key, fields[key], want)
			}
		}
	}
}

func TestUsageHandoffsRequirePersonalTracking(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		tracked bool
		want    int
	}{{"user", true, 1}, {"user", false, 0}, {"agent", true, 0}} {
		e := usageEvent{usageGroup: usageGroup{Mode: contextcli.Mode(tc.mode)}, ApprovalTracking: tc.tracked, ProtectedRequest: true, DesktopHandoffs: 2, DecisionHandoffs: 1, BrowserHandoffs: 3}
		g := summarizeUsage([]usageEvent{e})[0]
		if g.ApprovalTrackedCalls != tc.want || g.ProtectedCalls != tc.want || int(g.DesktopHandoffs) != 2*tc.want || int(g.DecisionHandoffs) != tc.want || int(g.BrowserHandoffs) != 3*tc.want || g.NewApproval != 0 || g.Logins != 0 {
			t.Fatalf("%s tracked=%v: %+v", tc.mode, tc.tracked, g)
		}
	}
}

func TestUsageNoInputCannotClaimApproval(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RIIDO_RUN_TOKEN", "")
	t.Setenv(diagnosticsEnv, dir)
	if err := runWithUsage([]string{"auth", "login", "--no-input", "--json"}); err == nil {
		t.Fatal("unexpected login")
	}
	events, err := readUsage(dir, time.Now().UTC(), "")
	if err != nil || len(events) != 1 {
		t.Fatalf("events=%d err=%v", len(events), err)
	}
	e := events[0]
	if !e.ApprovalTracking || e.ProtectedRequest || e.BrowserHandoffs != 0 || e.DesktopHandoffs != 0 || e.DecisionHandoffs != 0 || e.Exit != 3 || e.NewApproval || e.Login {
		t.Fatalf("unexpected result %+v", e)
	}
	t.Setenv(diagnosticsEnv, "")
	if err := runWithUsage([]string{"auth", "login", "--no-input", "--json"}); err == nil {
		t.Fatal("unexpected login")
	}
	events, err = readUsage(dir, time.Now().UTC(), "")
	if err != nil || len(events) != 1 || observedUsage.Load() != nil {
		t.Fatal("diagnostics still active")
	}
}
