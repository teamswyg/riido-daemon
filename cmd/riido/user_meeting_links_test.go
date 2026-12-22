package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func TestPersonalMeetingLinks(t *testing.T) {
	calls := 0
	service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Query     string
			Variables struct {
				Workspace, Team, Meeting string
				Page, Limit              int
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		v := req.Variables
		if !strings.Contains(req.Query, "getCLIMeetingLinks(") || v.Workspace != "qa-workspace" || v.Team != "qa-team" || v.Meeting != "qa-meeting" || v.Page != 2 || v.Limit != 1 {
			t.Fatal(req)
		}
		fmt.Fprint(w, `{"data":{"getCLIMeetingLinks":{"items":[{"id":"link-id","name":"회의록","url":"https://example.test","description":"회의 기록"}],"nextPage":null}}}`)
	})
	h := newContextHarness(t, nil)
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
	args := []string{"links", "qa-meeting", "--workspace", "qa-workspace", "--team-id", "qa-team", "--limit", "1", "--page", "2", "--json"}
	if err := runMeeting(h.io, args); err != nil || calls != 1 || !strings.Contains(h.stdout.String(), "link-id") {
		t.Fatal(err, calls, h.stderr.String(), h.stdout.String())
	}
	if err := runMeeting(h.io, []string{"links", "qa-meeting", "--workspace", "qa-workspace", "--team-id", "qa-team", "--page", "0"}); err == nil || calls != 1 {
		t.Fatal("잘못된 페이지에서 서버 요청", err, calls)
	}
}

func TestMeetingLinkByIDUsesScopedPagination(t *testing.T) {
	calls := 0
	service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct{ Variables userapi.MeetingLinksRequest }
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Variables.MeetingID != "qa-meeting" || req.Variables.Page != calls || req.Variables.Limit != 100 {
			t.Fatal("unexpected page")
		}
		links := make([]userapi.MeetingLink, 100)
		for i := range links {
			links[i].ID = fmt.Sprintf("link-%d", i)
		}
		next := 2
		page := userapi.MeetingLinksPage{Items: links, NextPage: &next}
		if calls == 2 {
			page = userapi.MeetingLinksPage{Items: []userapi.MeetingLink{{ID: "match", URL: "https://example.test", Description: "details"}}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"getCLIMeetingLinks": page}})
	})
	h := newContextHarness(t, nil)
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
	args := []string{"links", "qa-meeting", "--workspace", "qa-workspace", "--team-id", "qa-team", "--link-id", "match", "--json"}
	if err := runMeeting(h.io, args); err != nil || calls != 2 || !strings.Contains(h.stdout.String(), "details") || strings.Contains(h.stdout.String(), "link-99") {
		t.Fatal(err, calls, h.stdout.String())
	}
	if err := runMeeting(h.io, append(args, "--page", "1")); err == nil || calls != 2 {
		t.Fatal("mixed options accepted")
	}
}
