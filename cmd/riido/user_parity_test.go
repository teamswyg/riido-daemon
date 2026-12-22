package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestCLIWorkInspection(t *testing.T) {
	for _, cmd := range []string{"options workspace-members", "priorities task --team-id team", "changes --type deleted --team-id team --limit 20 --page 1"} {
		t.Run(cmd, func(t *testing.T) {
			h := newContextHarness(t, nil)
			svc := commentService(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"data":{"result":{"items":[]}}}`) })
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
			if err := runWork(h.io, strings.Fields(cmd+" --workspace workspace --json")); err != nil || !strings.Contains(h.stdout.String(), `"items"`) {
				t.Fatalf("read: %v %s", err, h.stdout.String())
			}
		})
	}
}

func TestStageAndProjectPreviews(t *testing.T) {
	for _, tc := range []struct {
		cmd, token string
		ok         bool
	}{
		{"work convert task --to intake --team-id team", "TO_INTAKE", true},
		{"work convert task --to intake --section-id section --team-id team", "", false},
		{"work trash RD-22 --team-id team", "trash", true},
		{"backlog update item --add-label-ids a,b --remove-label-ids c --team-id team", "removeLabelIds", true},
		{"backlog update item --add-label-ids a,b --remove-label-ids b --team-id team", "", false},
		{"backlog update item --attributes {\"importance\":0} --team-id team", "importance", true},
		{"intake update item --attributes {\"endDate\":null} --team-id team", "endDate", true},
		{"intake update item --attributes {\"teamId\":\"x\"} --team-id team", "", false},
		{"meeting edit m --expected-updated-at 2026-12-20T00:00:00Z --online false --clear-location --team-id team", "clearLocation", true},
		{"project edit p --expected-updated-at 2026-12-20T00:00:00Z --attributes {\"teamIds\":[\"t\"]}", "teamIds", true},
		{"milestone delete m --expected-updated-at 2026-12-20T00:00:00Z", "TRASH", true},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			h := newContextHarness(t, nil)
			a := strings.Fields(tc.cmd + " --workspace ws --json --dry-run")
			var err error
			switch a[0] {
			case "work":
				err = runWork(h.io, a[1:])
			case "project", "milestone":
				err = runProjectManagement(h.io, a[0], a[1:])
			case "backlog":
				err = runBacklog(h.io, a[1:])
			case "intake":
				err = runIntake(h.io, a[1:])
			case "meeting":
				err = runMeeting(h.io, a[1:])
			}
			if (err == nil) != tc.ok || tc.ok && !strings.Contains(h.stdout.String(), tc.token) {
				t.Fatalf("result %v %s", err, h.stdout.String())
			}
		})
	}
}
