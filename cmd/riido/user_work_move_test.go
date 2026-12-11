package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestMoveWorkPreview(t *testing.T) {
	for _, tc := range []struct{ flag, kind, id string }{
		{"--project-id p1", "project", "p1"},
		{"--milestone-id g1", "milestone", "g1"},
		{"--clear-project", "no_project", ""},
		{"--clear-milestone", "no_milestone", ""},
		{"--project-id p1 --clear-milestone", "", ""},
		{"--milestone-id g1 --project-id p1", "", ""},
		{"--milestone-id wrong/id", "", ""},
		{"--clear-project --confirm", "", ""},
		{"--project-id p1 --project-id p2", "", ""},
		{"--clear-project --confirm --dry-run --idempotency-key a", "", ""},
		{"", "", ""},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			h := newContextHarness(t, nil)
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
				t.Fatal("preview or invalid input reached account")
				return nil, nil
			}
			args := append([]string{"move", "RD-22", "--workspace", "w1", "--team-id", "t1", "--json"}, strings.Fields(tc.flag)...)
			err := runWork(h.io, args)
			if tc.kind == "" {
				if err == nil {
					t.Fatal("expected usage error")
				}
				return
			}
			if err != nil {
				t.Fatal(err, h.stdout.String())
			}
			var preview struct {
				Data struct {
					Completed         bool
					WorkspaceID, Work string
					Move              userauth.ProjectMove
				}
			}
			if err := json.Unmarshal(h.stdout.Bytes(), &preview); err != nil {
				t.Fatal(err)
			}
			result := preview.Data
			if result.Completed || result.Work != "RD-22" || result.WorkspaceID != "w1" || result.Move.TeamID != "t1" || result.Move.Destination != tc.kind || !result.Move.Valid() {
				t.Fatal(result)
			}
			if tc.id != "" && (result.Move.DestinationID == nil || *result.Move.DestinationID != tc.id) {
				t.Fatal(result)
			}
		})
	}
}

func TestMoveWorkPreviewWithHyphenID(t *testing.T) {
	h := newContextHarness(t, nil)
	id := "-12345678901234567890"
	if err := runWork(h.io, []string{"move", id, "--workspace", "w1", "--team-id", "t1", "--clear-milestone"}); err != nil || !strings.Contains(h.stdout.String(), id) {
		t.Fatal(err, h.stdout.String(), h.stderr.String())
	}
}
