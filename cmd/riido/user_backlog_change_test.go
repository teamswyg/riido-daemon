package main

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestBacklogCommandPreview(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		valid bool
	}{
		{[]string{"create", "--section-id", "s", "--title", "Plan"}, true},
		{[]string{"update", "b", "--section-id", "s"}, true},
		{[]string{"cancel", "b", "--reason", "duplicate"}, true},
		{[]string{"restore", "b"}, true},
		{[]string{"convert", hyphenID}, true},
		{[]string{"convert", "-backlog-id"}, false},
		{[]string{"convert"}, false},
		{[]string{"delete", "b"}, true},
		{[]string{"section-create", "--name", "Alpha"}, true},
		{[]string{"section-rename", "s", "--name", "Beta"}, true},
		{[]string{"section-move", "s", "--position", "1"}, true},
		{[]string{"section-delete", "s", "--include-items"}, true},
		{[]string{"section-move", "s", "--position", "0"}, false},
		{[]string{"delete", "b", "--include-items"}, false},
		{[]string{"update", "b"}, false},
	} {
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { t.Fatal("opened session"); return nil, nil }
		args := append(slices.Clone(tc.args), "--workspace", "ws", "--team-id", "team", "--dry-run", "--json")
		if err := runBacklog(h.io, args); (err == nil) != tc.valid {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if !tc.valid {
			continue
		}
		var out struct {
			Data struct {
				DryRun bool
				Change userauth.BacklogChange
			}
		}
		if err := json.Unmarshal(h.stdout.Bytes(), &out); err != nil || !out.Data.DryRun || out.Data.Change.WorkspaceID != "ws" {
			t.Fatalf("invalid preview %v: %v", tc.args, err)
		}
		if tc.args[0] == "section-move" && (out.Data.Change.Position == nil || *out.Data.Change.Position != 0) {
			t.Fatal("first section position was lost")
		}
	}
	h := newContextHarness(t, agentVars())
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
		t.Fatal("agent opened personal credentials")
		return nil, nil
	}
	if err := runBacklog(h.io, []string{"sections", "--team-id", "team"}); err == nil {
		t.Fatal("agent section read accepted")
	}
}
