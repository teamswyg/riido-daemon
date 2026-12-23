package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestBacklogLabelBoundary(t *testing.T) {
	ids := make([]string, 257)
	for i := range ids {
		ids[i] = fmt.Sprintf("label-%d", i)
	}
	for _, n := range []int{256, 257} {
		for _, conflict := range []bool{false, true} {
			h := newContextHarness(t, nil)
			args := []string{"update", "b", "--workspace", "ws", "--team-id", "team", "--dry-run", "--json", "--add-label-ids", strings.Join(ids[:n], ",")}
			if conflict {
				args = append(args, "--remove-label-ids", ids[n-1])
			}
			if err := runBacklog(h.io, args); (err != nil) != conflict {
				t.Fatalf("n=%d conflict=%t err=%v", n, conflict, err)
			}
			if conflict {
				continue
			}
			var out struct {
				Data struct {
					Change  userauth.BacklogChange
					Results any
				}
			}
			if json.Unmarshal(h.stdout.Bytes(), &out) != nil || !slices.Equal(out.Data.Change.AddLabelIDs, ids[:n]) || out.Data.Results != nil {
				t.Fatal("invalid preview")
			}
		}
	}
}

func TestPlanningResultFields(t *testing.T) {
	title := "changed"
	zero := 0
	no, yes := false, true
	cases := []struct {
		change any
		want   []string
	}{
		{userauth.BacklogChange{Action: "SECTION_RENAME", Title: &title, Position: &zero}, []string{"sectionName", "sectionOrder"}},
		{userauth.BacklogChange{Action: "SECTION_MOVE", Position: &zero}, []string{"sectionOrder"}},
		{userauth.BacklogChange{Action: "UPDATE", Title: &title, Attributes: map[string]any{"endDate": nil}, LabelIDs: &[]string{}, SectionID: "s"}, []string{"backlogSectionId", "endDate", "labelIds", "title"}},
		{userauth.IntakeChange{Action: "UPDATE", Title: &title, Attributes: map[string]any{"assigneeId": nil}}, []string{"assigneeId", "title"}},
		{userauth.MeetingEdit{Action: "RENAME", ClearLocation: &yes, Online: &no, ClearDescription: &yes, ExpectedUpdatedAt: "t"}, []string{"description", "isOnline", "meetingLocation"}},
		{userauth.MeetingEdit{Action: "RENAME", ClearColor: &yes}, []string{"colorPaletteId", "meetingColor"}},
		{userauth.MeetingEdit{Action: "CREATE", Title: "title"}, nil},
	}
	for _, tc := range cases {
		out := map[string]any{}
		addPlanningFields(out, tc.change)
		got, _ := out["updated_fields"].([]string)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%T: %v want %v", tc.change, got, tc.want)
		}
	}
}

func TestPlanningResultLink(t *testing.T) {
	var args contextcli.Args
	args.Profile, args.APIOrigin, args.Workspace = "staging", "https://monolith.api.riido.io", "workspace-one"
	for _, tc := range []struct{ action, key, number, url string }{
		{"CREATE", "RIID", "", "https://staging.v2.app.riido.io/workspace-one/teams/RIID/backlogs/work-one"},
		{"CONVERT", "", "RIID-12", "https://staging.v2.app.riido.io/workspace-one/teams/RIID/tasks/work-one"},
		{"CREATE", "../oops", "", ""},
	} {
		r := &userauth.PlanningReceipt{ID: "work-one", Action: tc.action, TeamKey: tc.key, KeyNumber: tc.number}
		out := map[string]any{"id": "work-one"}
		addPlanningLink(args, out, r)
		if got, _ := out["url"].(string); got != tc.url {
			t.Fatalf("%s link=%q", tc.action, got)
		}
		bad := args
		bad.Profile = "production"
		out = map[string]any{"id": "work-one"}
		addPlanningLink(bad, out, r)
		if out["url"] != nil {
			t.Error("wrong profile")
		}
	}
}
