package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestIntakeChangeValidatesBeforeOpeningCredentials(t *testing.T) {
	tests := []struct {
		args  []string
		valid bool
	}{
		{[]string{"create", "--title", "New request", "--content", "details"}, true},
		{[]string{"update", "req", "--title", "Revised"}, true},
		{[]string{"approve", "req", "--to", "task", "--status-id", "todo"}, true},
		{[]string{"approve", "req", "--to", "backlog", "--section-id", "section"}, true},
		{[]string{"reject", "req", "--reason", "duplicate"}, true},
		{[]string{"cancel", "req"}, true},
		{[]string{"restore", "req"}, true},
		{[]string{"delete", "req"}, true},
		{[]string{"approve", "req", "--to", "backlog"}, true},
		{[]string{"approve", "req", "--to", "backlog", "--status-id", "todo"}, false},
		{[]string{"approve", "req", "--to", "backlog", "--section-id", ""}, false},
		{[]string{"create", "--title", "요청", "--urgent", "critical", "--label-ids", "alpha,beta"}, true},
		{[]string{"create", "--title", "요청", "--urgent", "unknown"}, false},
		{[]string{"create", "--title", "요청", "--label-ids", "alpha,alpha"}, false},
		{[]string{"approve", "req", "--to", "task", "--section-id", "section"}, false},
		{[]string{"update", "req"}, false},
		{[]string{"delete", "req", "--permanent"}, false},
	}
	for _, tc := range tests {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			h := newContextHarness(t, nil)
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
				t.Fatal("preview or invalid command opened credentials")
				return nil, nil
			}
			args := append(slices.Clone(tc.args), "--workspace", "ws", "--team-id", "team", "--dry-run", "--json")
			if err := runIntake(h.io, args); (err == nil) != tc.valid {
				t.Fatal(err)
			}
			if tc.valid {
				var result struct {
					Warnings []contextcli.Warning
					Data     struct {
						DryRun bool
						Change userauth.IntakeChange
					}
				}
				if err := json.Unmarshal(h.stdout.Bytes(), &result); err != nil || !result.Data.DryRun || result.Data.Change.Action != strings.ToUpper(tc.args[0]) || result.Data.Change.WorkspaceID != "ws" {
					t.Fatalf("bad preview %s", h.stdout.String())
				}
				closed := tc.args[0] == "cancel" || tc.args[0] == "reject"
				if closed != slices.ContainsFunc(result.Warnings, func(w contextcli.Warning) bool { return w.Code == "INTAKE_CLOSED_STATUS" }) {
					t.Fatalf("unexpected close status warning %s", h.stdout.String())
				}
			}
		})
	}
	h := newContextHarness(t, agentVars())
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
		t.Fatal("agent opened personal session")
		return nil, nil
	}
	if err := runIntake(h.io, []string{"create", "--title", "x", "--workspace", "ws", "--team-id", "team", "--json"}); err == nil {
		t.Fatal("agent intake change accepted")
	}
}
