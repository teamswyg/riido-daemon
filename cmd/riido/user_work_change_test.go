package main

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestWorkChangePreviewDoesNotOpenCredentials(t *testing.T) {
	for _, test := range []struct {
		args   []string
		action string
	}{
		{[]string{"create", "--title", "첫 작업", "--member-ids", "member1,member2", "--status-id", "status1"}, "create"},
		{[]string{"update", "RD-22", "--expected-revision", strings.Repeat("b", 64), "--description", "새 설명", "--label-ids", ""}, "update"},
		{[]string{"update", "RD-22", "--add-member", "김유래", "--remove-label", "버그", "--no-input"}, "update"},
		{[]string{"start", "RD-22"}, "start"},
		{[]string{"done", "RD-22"}, "done"},
	} {
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
			t.Fatal("preview opened credentials")
			return nil, nil
		}
		args := append(slices.Clone(test.args), "--workspace", "workspace1", "--team-id", "team1", "--dry-run", "--json")
		if err := runWork(h.io, args); err != nil {
			t.Fatal(err)
		}
		var out struct {
			Data struct {
				Action, WorkspaceID, TeamID, Reference string
				DryRun                                 bool
				Changes                                map[string]any
			}
		}
		if err := json.Unmarshal(h.stdout.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if !out.Data.DryRun || out.Data.Action != test.action || out.Data.WorkspaceID != "workspace1" || out.Data.TeamID != "team1" {
			t.Fatalf("invalid preview %s", h.stdout.String())
		}
		if slices.Contains(test.args, "--add-member") && (out.Data.Reference != "RD-22" || out.Data.Changes["addMember"] != "김유래" || out.Data.Changes["removeLabel"] != "버그") {
			t.Fatal("named selection missing from preview")
		}
		if slices.Contains(test.args, "--description") && (out.Data.Reference != "RD-22" || out.Data.Changes["description"] != "새 설명" || out.Data.Changes["labelIds"] == nil) {
			t.Fatalf("lost explicit change %s", h.stdout.String())
		}
	}
}

func TestWorkEditCommandsReachTheUserSession(t *testing.T) {
	for _, args := range [][]string{{"update", "RD-22", "--expected-revision", strings.Repeat("b", 64), "--description", "**검토**"}, {"update", "RD-22", "--title", "다음 할 일"}, {"start", "RD-22"}, {"done", "RD-22", "--status-id", "completed-id"}} {
		h := newContextHarness(t, nil)
		called := false
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
			called = true
			return nil, errors.New("test session")
		}
		if err := runWork(h.io, append(args, "--workspace", "ws", "--team-id", "team", "--idempotency-key", "retry-1")); err == nil || !called {
			t.Fatalf("did not dispatch %s to the personal session", args[0])
		}
	}
}

func TestWorkChangeRejectsInvalidInputBeforeOpeningCredentials(t *testing.T) {
	for _, args := range [][]string{
		{"update", "RD-22", "--add-label", "QA", "--label-ids", "label"},
		{"update", "RD-22", "--add-member", "김유래", "--remove-member", "김유래"},
		{"update", "RD-22", "--add-label", "QA", "--add-label", "QA"},
		{"update", "RD-22", "--add-label", "id:"},
		{"update", "RD-22", "--add-label", "QA", "--clear-end-date"},
		{"create", "--title", "QA", "--add-member", "김유래"},
		{"update", "RD-22", "--estimate", "-1"},
		{"update", "RD-22", "--estimate", "2.4"},
		{"update", "RD-22", "--estimate", "2147483648"},
		{"update", "RD-22", "--estimate", "0", "--clear-estimate"},
		{"update", "RD-22", "--estimate", "1", "--add-label", "mixed scope"},
		{"update", "RD-22", "--clear-estimate", "--label-ids", "a"},
		{"create", "--title", "  "},
		{"update", "RD-22"},
		{"start", "RD-22", "--title", "wrong"},
		{"update", "RD-22", "--label-ids", "a,a"},
		{"update", "RD-22", "--priority-id", "impact", "--priority-score", "5.00000001"},
		{"update", "RD-22", "--priority-id", "impact", "--priority-score", "-1"},
		{"update", "RD-22", "--priority-id", "impact"},
		{"update", "RD-22", "--priority-score", "1"},
		{"create", "--title", "ok", "--status-id", "../bad"},
	} {
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
			t.Fatal("invalid input opened credentials")
			return nil, nil
		}
		if err := runWork(h.io, append(args, "--workspace", "w", "--team-id", "t", "--dry-run", "--json")); err == nil || !strings.Contains(h.stderr.String()+h.stdout.String(), "USAGE") {
			t.Fatalf("expected usage for %v: %v %s", args, err, h.stderr.String())
		}
	}
}

func TestWorkEstimatePreviewDistinguishesZeroClearAndOmission(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--estimate", "0"}, `{"estimate":0}`},
		{[]string{"--estimate", "2147483647"}, `{"estimate":2147483647}`},
		{[]string{"--clear-estimate"}, `{"clearEstimate":true}`},
		{[]string{"--title", "keep"}, `{"title":"keep"}`},
	} {
		h := newContextHarness(t, nil)
		args := append([]string{"update", "RD-22", "--workspace", "w", "--team-id", "t", "--dry-run", "--json"}, tc.args...)
		if err := runWork(h.io, args); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Data struct{ Changes map[string]any }
		}
		if err := json.Unmarshal(h.stdout.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		fields, err := json.Marshal(got.Data.Changes)
		if err != nil || string(fields) != tc.want {
			t.Fatalf("preview for %v = %s, want %s", tc.args, fields, tc.want)
		}
	}
}

func TestBodyVersionMatchesEditedDraft(t *testing.T) {
	revision := strings.Repeat("a", 64)
	for _, tc := range []struct {
		flags []string
		valid bool
	}{
		{[]string{"--description", "D", "--expected-revision", revision}, true},
		{[]string{"--description=", "--expected-revision", revision}, true},
		{[]string{"--description", "D", "--expected-revision", "bad"}, false},
		{[]string{"--description", "D", "--expected-revision", revision, "--expected-revision", revision}, false},
		{[]string{"--title", "name", "--expected-revision", revision}, false},
		{[]string{"--description", "D"}, false},
	} {
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { t.Fatal("unexpected session"); return nil, nil }
		args := append([]string{"update", "RD-22", "--workspace", "ws", "--team-id", "team", "--dry-run", "--json"}, tc.flags...)
		err := runWork(h.io, args)
		if (err == nil) != tc.valid || tc.valid && !strings.Contains(h.stdout.String(), revision) {
			t.Errorf("%v: %v, %s", tc.flags, err, h.stdout.String())
		}
	}
}

func TestRepeatedLabelPreviews(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{"--add-label", "alpha", "--add-label", "beta"}, 2},
	} {
		h := newContextHarness(t, nil)
		args := append([]string{"update", "RD-22", "--workspace", "workspace-one", "--team-id", "team-one", "--dry-run", "--json", "--idempotency-key", "qa-steps"}, tc.args...)
		if err := runWork(h.io, args); err != nil {
			t.Fatal(err, h.stdout.String())
		}
		var out struct {
			Data struct{ Steps []workEditStep }
		}
		if err := json.Unmarshal(h.stdout.Bytes(), &out); err != nil || len(out.Data.Steps) != tc.want {
			t.Fatalf("preview: %v %s", err, h.stdout.String())
		}
		seen := map[string]bool{}
		for _, v := range out.Data.Steps {
			if v.Key == "" || seen[v.Key] || v.Status != "not_attempted" {
				t.Fatal(v)
			}
			seen[v.Key] = true
		}
	}
}

func TestAtomicWorkPreview(t *testing.T) {
	for _, target := range []string{"", "--project-id", "--milestone-id"} {
		h := newContextHarness(t, nil)
		args := []string{"update", "RD-22", "--workspace", "ws", "--team-id", "team", "--title", "Review", "--importance", "0", "--estimate", "3", "--clear-start-date", "--end-date", "2026-12-31", "--dry-run", "--json", "--idempotency-key", "abc"}
		if target != "" {
			args = append(args, target, "dest")
		}
		if err := runWork(h.io, args); err != nil {
			t.Fatal(err, h.stdout.String())
		}
		var out struct {
			Data struct {
				Atomic  bool
				Steps   []workEditStep
				Changes map[string]any
			}
		}
		if err := json.Unmarshal(h.stdout.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		c := out.Data.Changes
		if !out.Data.Atomic || len(out.Data.Steps) != 0 || c["title"] != "Review" || c["importance"] != float64(0) || c["estimate"] != float64(3) || c["clearStartDate"] != true || c["endDate"] == nil || target == "--project-id" && c["projectId"] != "dest" || target == "--milestone-id" && c["milestoneId"] != "dest" {
			t.Fatal(h.stdout.String())
		}
	}
	for _, bad := range [][]string{{"--project-id", "other"}, {"--milestone-id", "m"}, {"--clear-project"}, {"--clear-milestone"}, {"--clear-parent"}, {"--parent", "RD-23"}, {"--description", "D", "--expected-revision", strings.Repeat("a", 64)}} {
		h := newContextHarness(t, nil)
		if err := runWork(h.io, append([]string{"update", "RD-22", "--workspace", "ws", "--team-id", "team", "--project-id", "dest", "--dry-run", "--json"}, bad...)); err == nil {
			t.Fatal("invalid parent combination", bad)
		}
	}
}

func TestAtomicWorkClearDestination(t *testing.T) {
	for flag, field := range map[string]string{"--clear-project": "clearProject", "--clear-milestone": "clearMilestone", "--clear-parent": "clearParent"} {
		h := newContextHarness(t, nil)
		if err := runWork(h.io, []string{"update", "RD-22", "--workspace", "ws", "--team-id", "team", "--title", "clear", flag, "--dry-run", "--json"}); err != nil {
			t.Fatal(err)
		}
		var preview struct {
			Data struct{ Changes map[string]any }
		}
		if err := json.Unmarshal(h.stdout.Bytes(), &preview); err != nil || preview.Data.Changes[field] != true || preview.Data.Changes["title"] != "clear" {
			t.Fatal("missing clear option", h.stdout.String())
		}
	}
}
