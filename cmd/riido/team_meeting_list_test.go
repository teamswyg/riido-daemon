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

func TestPersonalMeetingListWithoutWork(t *testing.T) {
	calls := 0
	service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Query     string
			Variables struct {
				Workspace, Team, Query, From, Until string
				Page, Limit                         int
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		v := req.Variables
		if !strings.Contains(req.Query, "getCLIMeetingList(") || v.Workspace != "qa-workspace" || v.Team != "qa-team" || v.Query != "weekly" || v.Page != 2 || v.Limit != 1 || v.From != "2026-12-08" || v.Until != "2026-12-09" {
			t.Fatal(req)
		}
		fmt.Fprint(w, `{"data":{"getCLIMeetingList":{"items":[{"id":"qa-meeting","title":"weekly","startTime":"2026-12-09T01:00:00Z","endTime":null}],"nextPage":null}}}`)
	})
	h := newContextHarness(t, nil)
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
	args := []string{"list", "--workspace", "qa-workspace", "--team-id", "qa-team", "--query", "weekly", "--from", "2026-12-08", "--until", "2026-12-09", "--page", "2", "--limit", "1", "--json"}
	if err := runMeeting(h.io, args); err != nil || calls != 1 || !strings.Contains(h.stdout.String(), "qa-meeting") {
		t.Fatal(err, calls, h.stderr.String(), h.stdout.String())
	}
}

func TestMeetingTrashPreviewReadsOnlySelectedMeeting(t *testing.T) {
	for _, meetingID := range []string{"qa-meeting", hyphenID} {
		t.Run(meetingID, func(t *testing.T) {
			calls := 0
			service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				var req struct {
					Query     string
					Variables map[string]any
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(req.Query, "getCLIMeetingList") || strings.Contains(req.Query, "mutation") || req.Variables["meetingId"] != meetingID || req.Variables["limit"] != float64(1) {
					t.Fatal(req)
				}
				fmt.Fprintf(w, `{"data":{"getCLIMeetingList":{"items":[{"id":%q,"title":"QA Meeting","updatedAt":"2026-12-09T01:00:00.123456Z"}],"nextPage":null}}}`, meetingID)
			})
			h := newContextHarness(t, nil)
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
			args := []string{"delete", meetingID, "--team-id", "qa-team", "--workspace", "qa-workspace", "--json"}
			if err := runMeeting(h.io, args); err != nil || calls != 1 || !strings.Contains(h.stdout.String(), "2026-12-09T01:00:00.123456Z") {
				t.Fatal(err, calls, h.stdout.String())
			}
			if err := runMeeting(h.io, append(args, "--confirm")); err == nil || calls != 1 {
				t.Fatal("unconfirmed version reached API", err)
			}
		})
	}
}
