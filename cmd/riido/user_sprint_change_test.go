package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestSprintCommandPreview(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		valid bool
	}{
		{[]string{"create", "--title", "Sprint"}, true},
		{[]string{"create"}, false},
		{[]string{"update", "s", "--description", "done"}, true},
		{[]string{"update", "s"}, false},
		{[]string{"delete", "s"}, true},
		{[]string{"add-work", "s", "--work-id", "t"}, true},
		{[]string{"remove-work", "s"}, false},
	} {
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
			if tc.args[0] != "create" || !tc.valid {
				t.Fatal("unexpected read")
			}
			return commentService(t, func(w http.ResponseWriter, r *http.Request) {
				var q struct{ Query string }
				if err := json.NewDecoder(r.Body).Decode(&q); err != nil || !strings.Contains(q.Query, "previewCLISprint(") {
					t.Error("unexpected operation")
					return
				}
				fmt.Fprint(w, `{"data":{"previewCLISprint":{"scheduled":true,"startDate":"2026-12-20T15:00:00Z","endDate":"2027-01-03T15:00:00Z"}}}`)
			}), nil
		}
		args := append(slices.Clone(tc.args), "--workspace", "ws", "--team-id", "team", "--dry-run", "--json")
		if err := runSprint(h.io, args); (err == nil) != tc.valid {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if !tc.valid {
			continue
		}
		var out struct {
			Data struct {
				DryRun bool
				Change userauth.SprintChange
			}
		}
		if err := json.Unmarshal(h.stdout.Bytes(), &out); err != nil || !out.Data.DryRun || out.Data.Change.WorkspaceID != "ws" {
			t.Fatalf("invalid preview %v: %v", tc.args, err)
		}
	}
	h := newContextHarness(t, agentVars())
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
		t.Fatal("agent opened personal credentials")
		return nil, nil
	}
	if err := runSprint(h.io, []string{"current", "--team-id", "team"}); err == nil {
		t.Fatal("agent sprint read accepted")
	}
}
