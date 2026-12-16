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

func TestPersonalMeetingTemplates(t *testing.T) {
	calls := 0
	service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Query     string
			Variables struct {
				Workspace, Team, Query string
				Page, Limit            int
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		v := req.Variables
		if !strings.Contains(req.Query, "getCLIMeetingTemplates(") || v.Workspace != "qa-workspace" || v.Team != "qa-team" || v.Query != "주간" || v.Page != 2 || v.Limit != 1 {
			t.Fatal(req)
		}
		fmt.Fprint(w, `{"data":{"getCLIMeetingTemplates":{"items":[{"id":"template-id","title":"주간 회의","updatedAt":"2026-12-09T08:15:00Z","repeatType":"weekly","timezone":"Asia/Seoul","nextOccurrence":"2026-12-16T10:00:00+09:00"}],"nextPage":null}}}`)
	})
	h := newContextHarness(t, nil)
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
	args := []string{"templates", "--query", "주간", "--workspace", "qa-workspace", "--team-id", "qa-team", "--limit", "1", "--page", "2", "--json"}
	if err := runMeeting(h.io, args); err != nil || calls != 1 || !strings.Contains(h.stdout.String(), "template-id") {
		t.Fatal(err, calls, h.stderr.String(), h.stdout.String())
	}
	if err := runMeeting(h.io, []string{"templates", "--query", "주간", "--workspace", "qa-workspace", "--team-id", "qa-team", "--page", "0"}); err == nil || calls != 1 {
		t.Fatal("잘못된 페이지에서 서버 요청", err, calls)
	}
	agent := newContextHarness(t, map[string]string{contextcli.EnvRunToken: "fixture-run"})
	agent.io.userSession = h.io.userSession
	if err := runMeeting(agent.io, args); err == nil || calls != 1 {
		t.Fatal("agent must not use personal session")
	}
}
