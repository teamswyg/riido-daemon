package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestMeetingDiscoveryDetails(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		args                 []string
		field, reply, expect string
	}{
		{"timestamp", []string{"list", "--from", "2026-12-09T11:00:00.003+09:00", "--until", "2026-12-09T03:05:00Z", "--view", "full"}, "meetingAttendees", `{"getCLIMeetingList":{"total":3,"items":[{"id":"meeting-id","title":"weekly","updatedAt":"2026-12-09T00:00:00Z","details":{"id":"meeting-id","title":"weekly","isAllDay":false,"meetingAttendees":[{"id":"att-id","memberOrder":2}]}}],"nextPage":2}}`, "att-id"},
		{"calendar", []string{"list", "--calendar", "--from", "2026-12-09", "--until", "2026-12-10"}, "recurringMeeting", `{"getCLIMeetingList":{"total":1,"items":[{"id":"meeting-id","title":"weekly","details":{"id":"meeting-id","isInstance":true,"recurringMeeting":{"id":"template-id"}}}],"nextPage":null}}`, "template-id"},
		{"templates", []string{"templates", "--view", "full"}, "descriptionContext", `{"getCLIMeetingTemplates":{"total":1,"items":[{"id":"temp-id","title":"weekly","updatedAt":"2026-12-09T00:00:00Z","templateInformation":{"id":"info-id","descriptionContext":"weekly-detail"},"repetition":{"id":"rule-id","dayOfWeek":"MON"}}],"nextPage":null}}`, "weekly-detail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Query     string
					Variables map[string]any
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !strings.Contains(req.Query, tc.field) {
					t.Errorf("request %#v %v", req, err)
				}
				if tc.name == "timestamp" && req.Variables["from"] != "2026-12-09T11:00:00.003+09:00" {
					t.Error("lost precision")
				}
				fmt.Fprint(w, `{"data":`+tc.reply+`}`)
			})
			h := newContextHarness(t, nil)
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
			args := append(append([]string(nil), tc.args...), "--workspace", "qa-workspace", "--team-id", "qa-team", "--limit", "1", "--json")
			if err := runMeeting(h.io, args); err != nil || !strings.Contains(h.stdout.String(), tc.expect) || !strings.Contains(h.stdout.String(), "lastPage") {
				t.Fatal(err, h.stdout.String(), h.stderr.String())
			}
		})
	}
}

func TestServerDefaultMeetingCLI(t *testing.T) {
	for _, tc := range []struct {
		options []string
		ok      bool
	}{{nil, true}, {[]string{"--color", "#ffaacc"}, true}, {[]string{"--title", "title"}, false}, {[]string{"--start", "2026-12-09T11:00:00Z"}, false}} {
		h := newContextHarness(t, nil)
		args := append([]string{"create", "--workspace", "qa-workspace", "--team-id", "qa-team", "--dry-run", "--json"}, tc.options...)
		if err := runMeeting(h.io, args); (err == nil) != tc.ok {
			t.Fatalf("args %v err %v %s", args, err, h.stdout.String())
		}
	}
}
