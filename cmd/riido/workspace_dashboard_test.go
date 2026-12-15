package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestDashboardPageMatchesScope(t *testing.T) {
	const args = "dashboard --workspace ws --team-id team --from 2026-03-01 --limit 1"
	const row = `{"id":"a","keyNumber":"A-1","title":"first","status":"notStarted"}`
	const page = `{"workspaceId":"ws","teamId":"team","timezone":"UTC","from":"2026-03-01","through":"2026-03-01","notStarted":1,"inProgress":1,"completed":0,"overdue":1,"page":1,"nextPage":2,"tasks":[` + row + `]}`
	reply := page
	client := &http.Client{Transport: threadCLITransport(func(r *http.Request) (*http.Response, error) {
		var req struct {
			Query     string
			Variables userapi.DashboardRequest
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || !strings.Contains(req.Query, "getCLIDashboard(") || req.Variables != (userapi.DashboardRequest{WorkspaceID: "ws", TeamID: "team", From: "2026-03-01", Through: "2026-03-01", Page: 1, Limit: 1}) {
			t.Fatal(req)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"data":{"getCLIDashboard":` + reply + `}}`))}, nil
	})}
	store := &cliMemoryStore{present: true, credential: userauth.Credential{SessionID: "fixture-session", AccessToken: "fixture-access", RefreshToken: "fixture-refresh", TokenType: "Bearer", ExpiresAt: time.Now().Add(time.Hour)}}
	service, err := standalonecli.New(standalonecli.Config{APIOrigin: "https://monolith.api.riido.io", Store: store, HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	run := func(flags string) (string, error) {
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
		err := runWorkspace(h.io, strings.Fields(args+flags))
		return h.stdout.String(), err
	}
	if s, err := run(""); err != nil || !strings.Contains(s, "기한 초과 1") || !strings.Contains(s, "--page 2") || !strings.Contains(s, "A-1") {
		t.Fatal(s, err)
	}
	s, err := run(" --json")
	var got struct{ Data userapi.Dashboard }
	if err != nil || json.Unmarshal([]byte(s), &got) != nil || got.Data.Overdue != 1 || len(got.Data.Tasks) != 1 || got.Data.Tasks[0].KeyNumber != "A-1" {
		t.Fatal(s, err)
	}
	for _, bad := range []string{strings.Replace(page, `"team"`, `"wrong"`, 1), strings.Replace(page, `"nextPage":2`, `"nextPage":1`, 1), strings.Replace(page, row, "", 1), strings.Replace(page, "UTC", "local", 1)} {
		reply = bad
		if out, err := run(" --json"); err == nil || strings.Contains(out, "first") {
			t.Fatal("mismatched report returned", out)
		}
	}
}

func TestDashboardInvalidRequestBeforeLogin(t *testing.T) {
	for _, flags := range []string{"--from 2026-02-29", "--from 2026-02-01 --through 2025-12-31", "--from 2026-02-01 --limit 101", "--from 2026-02-01 --page 0", "--from 2026-02-01 --cursor opaque", "--from 2026-02-01 --page 2147483648"} {
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
			t.Fatal("unexpected credential access")
			return nil, nil
		}
		if runWorkspace(h.io, strings.Fields("dashboard --workspace ws --team-id team "+flags)) == nil {
			t.Fatal(flags)
		}
	}
}
