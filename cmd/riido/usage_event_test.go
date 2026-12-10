package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUsageStoresOnlyStaticCommandAndPublicOutcome(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(diagnosticsEnv, dir)
	t.Setenv("RIIDO_RUN_TOKEN", "")
	secret := "private-content-canary"
	if observedCommand([]string{"unknown", secret}) != "" {
		t.Fatal("unknown command captured")
	}
	if err := runWithUsage([]string{"work", "create", "--title", secret, "--workspace", "workspace-private", "--team-id", "team-private", "--dry-run", "--json"}); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "riido-cli-usage-v1", "*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatal(err, files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil || strings.Contains(string(data), "private") || strings.Contains(string(data), "--") {
		t.Fatal("argument value or flag escaped")
	}
	events, err := readUsage(dir, time.Now().UTC(), "")
	if err != nil || len(events) != 1 || events[0].Command != "work create" || events[0].Exit != 0 || !usageIDPattern.MatchString(events[0].RequestID) {
		t.Fatal(err, events)
	}
}

func TestUsageRetentionAndModeGrouping(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	e := usageEvent{usageGroup: usageGroup{Command: "work create", Version: "dev", OS: "linux", Mode: "user"}, Millis: 80, RequestID: "cli_1111111111111111"}
	save := func(day int) {
		t.Helper()
		if err := saveUsage(dir, now.AddDate(0, 0, day), e); err != nil {
			t.Fatal(err)
		}
	}
	save(-7)
	save(-6)
	e.Millis = 120
	e.Exit = 3
	e.RequestID = "cli_2222222222222222"
	save(0)
	e.Mode = "agent"
	e.RequestID = "cli_3333333333333333"
	save(0)
	if _, err := os.Stat(filepath.Join(dir, "riido-cli-usage-v1", "2026-12-03.jsonl")); !os.IsNotExist(err) {
		t.Fatal("expired events retained")
	}
	all, err := readUsage(dir, now, "")
	if err != nil || len(all) != 3 {
		t.Fatal(err, all)
	}
	rows := summarizeUsage(all)
	if len(rows) != 2 || rows[1].Mode != "user" || rows[1].SuccessPercent != 50 || rows[1].AverageMillis != 100 || rows[1].AuthRequired != 1 {
		t.Fatal(rows)
	}
	selected, err := readUsage(dir, now, e.RequestID)
	if err != nil || len(selected) != 1 || selected[0] != e {
		t.Fatal(err, selected)
	}
}
