package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestMeetingChangeOfflinePreviewAndValidation(t *testing.T) {
	for _, tc := range []struct {
		command, options, action string
	}{
		{"create", "--title 회의 --start 2027-02-10T15:00:00+09:00 --end 2027-02-10T16:00:00+09:00", "CREATE"},
		{"create", "--title 회의 --start 2027-02-10T15:00:00+09:00 --end 2027-02-10T14:00:00+09:00", ""},
		{"edit", "--title 회의 --expected-updated-at 2027-01-02T12:00:00Z", "RENAME"},
		{"card-add", "--body 안건 --group-id group-id", "ADD_CARD"},
		{"card-edit", "--card-id card-id --body 안건 --expected-revision " + strings.Repeat("a", 64), "EDIT_CARD"},
		{"card-edit", "--card-id card-id --body 안건", ""},
		{"work-link", "--work-id task-id", "LINK_WORK"},
		{"work-unlink", "--work-id task-id", "UNLINK_WORK"},
		{"work-link", "--work-id task-id --confirm", ""},
		{"link-add", "--url https://example.org/doc", "ADD_LINK"},
		{"link-edit", "--link-id link-a --name revised --dry-run", "EDIT_LINK"},
		{"link-delete", "--link-id link-a", "DELETE_LINK"},
		{"card-delete", "--card-id card-a", "DELETE_CARD"},
		{"card-convert", "--card-id card-a --title Follow-up", "CONVERT_CARD"},
		{"card-convert", "--card-id card-a", ""},
		{"card-delete", "--card-id card-a --confirm", ""},
		{"link-delete", "--link-id link-a --confirm --dry-run --idempotency-key test", ""},
		{"link-add", "--url javascript:alert(1)", ""},
		{"link-add", "--url https://user:pass@example.org/", ""},
		{"link-edit", "--link-id link-a", ""},
		{"link-edit", "--name revised", ""},
		{"card-delete", "--card-id ../other", ""},
	} {
		t.Run(tc.command+" "+tc.options, func(t *testing.T) {
			h := newContextHarness(t, nil)
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
				t.Fatal("preview or invalid input opened a session")
				return nil, nil
			}
			args := []string{tc.command}
			if tc.command != "create" {
				args = append(args, "meeting-a")
			}
			args = append(args, "--workspace", "workspace-a", "--team-id", "team-a", "--json")
			args = append(args, strings.Fields(tc.options)...)
			err := runMeeting(h.io, args)
			if len(h.daemon.requests) != 0 {
				t.Fatal("contacted the daemon")
			}
			if tc.action == "" {
				if err == nil {
					t.Fatal("unsafe input accepted")
				}
				return
			}
			out := h.stdout.String()
			expectedTarget := "meeting-a"
			if tc.command == "create" {
				expectedTarget = "2027-02-10T15:00:00+09:00"
			}
			if err != nil || !json.Valid([]byte(out)) || !strings.Contains(out, tc.action) || !strings.Contains(out, expectedTarget) || !strings.Contains(strings.ReplaceAll(out, " ", ""), "\"completed\":false") {
				t.Fatalf("preview error %v, output %s, stderr %s", err, out, h.stderr.String())
			}
		})
	}
}
