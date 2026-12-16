package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestMeetingSchedulePreview(t *testing.T) {
	for _, tc := range []struct{ cmd, flags, want string }{
		{"from-template", "", "CREATE_ONCE"},
		{"from-template", "--timezone Asia/Seoul", ""},
		{"from-template", "--confirm", ""},
		{"repeat", "--frequency weekly --days mon,wed --timezone Asia/Seoul", "SET_REPEAT"},
		{"repeat", "--frequency daily --timezone America/New_York --dry-run", "SET_REPEAT"},
		{"repeat", "--frequency monthly --timezone UTC", "SET_REPEAT"},
		{"repeat", "--frequency monthly --days wed --timezone UTC", ""},
		{"repeat", "--frequency weekly --timezone Asia/Seoul", ""},
		{"repeat", "--frequency weekly --days tue,tue --timezone UTC", ""},
		{"repeat", "--frequency weekly --days mon,invalid --timezone UTC", ""},
		{"repeat", "--frequency daily --timezone Bad/Timezone", ""},
		{"repeat", "--frequency daily --timezone UTC --confirm --dry-run --idempotency-key test", ""},
	} {
		t.Run(tc.cmd+" "+tc.flags, func(t *testing.T) {
			h := newContextHarness(t, nil)
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { t.Fatal("unexpected login"); return nil, nil }
			args := append([]string{tc.cmd, "template-a", "--workspace", "ws", "--team-id", "team", "--start", "2027-04-05", "--expected-updated-at", "2026-12-09T08:15:00Z", "--json"}, strings.Fields(tc.flags)...)
			err := runMeeting(h.io, args)
			if len(h.daemon.requests) != 0 {
				t.Fatal("unexpected daemon request")
			}
			if tc.want == "" {
				if err == nil {
					t.Fatal("accepted invalid schedule")
				}
				return
			}
			if err != nil || !json.Valid(h.stdout.Bytes()) || !strings.Contains(h.stdout.String(), tc.want) || !strings.Contains(h.stdout.String(), "template-a") {
				t.Fatal(err, h.stderr.String(), h.stdout.String())
			}
			agent := newContextHarness(t, map[string]string{contextcli.EnvRunToken: "fixture"})
			agent.io.userSession = h.io.userSession
			if runMeeting(agent.io, args) == nil {
				t.Fatal("unexpected agent access")
			}
		})
	}
}
