package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func useLocalZone(t *testing.T, name string) {
	t.Helper()
	zone, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	//nolint:gosmopolitan // The test stands in for terminals in different zones.
	previous := time.Local
	time.Local = zone                           //nolint:gosmopolitan // Same as above.
	t.Cleanup(func() { time.Local = previous }) //nolint:gosmopolitan // Same as above.
}

func TestSprintPeriodUsesTheReadersZone(t *testing.T) {
	const row = `{"id":"s1","sprintNumber":1,"title":"Plan","description":"","state":"planned","startDate":"2026-12-24T15:00:00.000Z","endDate":"2027-01-07T15:00:00.000Z"}`
	for _, tc := range []struct{ zone, period string }{
		{"Asia/Seoul", "2026-12-25 00:00 KST ~ 2027-01-08 00:00 KST (종료 시각 제외)"},
		{"UTC", "2026-12-24 15:00 UTC ~ 2027-01-07 15:00 UTC (종료 시각 제외)"},
		{"America/New_York", "2026-12-24 10:00 EST ~ 2027-01-07 10:00 EST (종료 시각 제외)"},
	} {
		t.Run(tc.zone, func(t *testing.T) {
			useLocalZone(t, tc.zone)
			run := func(args ...string) string {
				h := newContextHarness(t, nil)
				h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
					return commentService(t, func(w http.ResponseWriter, _ *http.Request) {
						if args[0] == "list" {
							fmt.Fprint(w, `{"data":{"getSprints":{"sprints":[`+row+`],"meta":{"total":1,"currentPage":1,"lastPage":1,"nextPage":null,"prevPage":null}}}}`)
							return
						}
						fmt.Fprint(w, `{"data":{"item":`+row+`}}`)
					}), nil
				}
				if err := runSprint(h.io, append(args, "--workspace", "ws", "--team-id", "team")); err != nil {
					t.Fatal(args, err, h.stderr.String())
				}
				return h.stdout.String()
			}
			for _, command := range []string{"list", "current"} {
				if out := run(command); !strings.Contains(out, tc.period) {
					t.Errorf("%s: %q", command, out)
				}
				if out := run(command, "--json"); !strings.Contains(out, `"2026-12-24T15:00:00.000Z"`) || !strings.Contains(out, `"2027-01-07T15:00:00.000Z"`) {
					t.Errorf("%s --json changed the server value: %s", command, out)
				}
			}
		})
	}
}

func TestLocalStampKeepsUnreadableValues(t *testing.T) {
	useLocalZone(t, "Asia/Seoul")
	for in, want := range map[string]string{
		"2026-12-16T10:00:00+09:00": "2026-12-16 10:00 KST",
		"":                          "",
		"unknown":                   "unknown",
	} {
		if got := localStamp(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
