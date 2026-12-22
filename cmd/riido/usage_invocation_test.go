package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUsageOmitsHelpAndKeepsCommandOutcomes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(diagnosticsEnv, dir)
	t.Setenv("RIIDO_RUN_TOKEN", "")
	for _, args := range [][]string{
		{"auth", "login", "-h"},
		{"work", "create", "--help"},
		{"whoami", "--help"},
		{"workspace", "integration", "--help"},
		{"agents", "start", "--help"},
	} {
		if err := runWithUsage(args); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	events, err := readUsage(dir, now, "")
	if err != nil || len(events) != 0 {
		t.Fatalf("help became %d calls: %v", len(events), err)
	}
	// A flag-looking title is a value. It must not hide a real preview.
	if err := runWithUsage([]string{"work", "create", "--title", "--help", "--workspace", "ws", "--team-id", "team", "--dry-run", "--json"}); err != nil {
		t.Fatal(err)
	}
	// An invalid team ID prevents any submission. A flag-looking title must not turn a failed command into a preview.
	if err := runWithUsage([]string{"work", "create", "--title", "--dry-run", "--team-id", "invalid/id", "--json"}); err == nil {
		t.Fatal("invalid command succeeded")
	}
	events, err = readUsage(dir, now, "")
	if err != nil || len(events) != 2 || len(summarizeUsage(events)) != 2 {
		t.Fatalf("preview and command must be separate: %v %+v", err, events)
	}
	for i, want := range []string{"dry_run", "command"} {
		e := events[i]
		if e.RequestID == "" || (e.Exit == 0) != (i == 0) || e.Invocation != want {
			t.Fatalf("outcome %d: %+v", i, e)
		}
		match, err := readUsage(dir, now, e.RequestID)
		if err != nil || len(match) != 1 || match[0] != e {
			t.Fatalf("request lookup: %+v %v", match, err)
		}
	}
}

func TestUsageInvocationHistoryAndPrivacy(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	root, err := usageRoot(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = root.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "riido-cli-usage-v1", now.Format(time.DateOnly)+".jsonl")
	const prefix = `{"command":"work create","os":"darwin","mode":"user","version":"dev","exit":0,"duration_ms":42`
	records := strings.Join([]string{
		prefix + "}",
		prefix + `,"invocation":"command"}`,
		prefix + `,"invocation":"dry_run"}`,
		prefix + `,"invocation":"private-content-canary"}`,
	}, "\n") + "\n"
	if err = os.WriteFile(path, []byte(records), 0o600); err != nil {
		t.Fatal(err)
	}
	events, err := readUsage(dir, now, "")
	if err != nil || len(events) != 3 {
		t.Fatalf("legacy and known kinds only: %d %v", len(events), err)
	}
	if events[0].Invocation != "" {
		t.Fatal("historical records must remain unclassified")
	}
	groups := summarizeUsage(events)
	report, err := json.Marshal(groups)
	if err != nil || len(groups) != 3 || groups[0].Invocation != "command" || groups[1].Invocation != "dry_run" || groups[2].Invocation != "legacy" || strings.Contains(string(report), "private-content-canary") {
		t.Fatalf("unexpected report: %s %v", report, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != records {
		t.Fatal("history was modified")
	}
}

func TestUsageAgentPreviewIsSeparateFromCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(diagnosticsEnv, dir)
	const secret = "private-run-canary"
	t.Setenv("RIIDO_RUN_TOKEN", secret)
	for _, flags := range [][]string{{"--dry-run"}, nil} {
		args := []string{"work", "create", "--title", "private-title-canary", "--team-id", "team", "--json"}
		if err := runWithUsage(append(args, flags...)); err == nil {
			t.Fatal("agent must not create work through a personal session")
		}
	}
	events, err := readUsage(dir, time.Now().UTC(), "")
	if err != nil || len(events) != 2 || events[0].Invocation != "dry_run" || events[1].Invocation != "command" {
		t.Fatalf("agent invocations: %+v %v", events, err)
	}
	for _, e := range events {
		if e.Mode != "agent" || e.RequestID == "" || e.Exit == 0 || e.Login || e.NewApproval || e.ApprovalReused {
			t.Fatalf("unexpected agent result: %+v", e)
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "riido-cli-usage-v1", "*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatal("missing local events", err)
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(data), "canary") || strings.Contains(string(data), "--") {
			t.Fatal("argument or credential in local events", err)
		}
	}
}
