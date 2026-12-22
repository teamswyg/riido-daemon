package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestOrganizationApprovalUsesFixedBrowserAndSeparateDecision(t *testing.T) {
	id := strings.Repeat("a", 64)
	calls, opens := 0, 0
	client := &http.Client{Transport: threadCLITransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var op struct {
			Query     string
			Variables struct {
				Input struct{ WorkspaceID, Action, TeamID, Name string }
				ID    string
			}
		}
		if r.URL.String() != "https://monolith.api.riido.io/graphql" || r.Header.Get("Authorization") != "Bearer fixture-access" || json.NewDecoder(r.Body).Decode(&op) != nil {
			t.Fatal("unexpected API request")
		}
		key, state := "prepareCLIOrganizationChange", "pending"
		if strings.Contains(op.Query, "getCLIOrganizationChange(") {
			if op.Variables.ID != id {
				t.Fatal("wrong request ID")
			}
			key, state = "getCLIOrganizationChange", "applied"
		} else if !strings.Contains(op.Query, "prepareCLIOrganizationChange(") || op.Variables.Input.WorkspaceID != "ws" || op.Variables.Input.TeamID != "team" || op.Variables.Input.Action != "team-rename" || op.Variables.Input.Name != "QA" {
			t.Fatal("unexpected proposal", op)
		}
		data := `{"data":{"` + key + `":{"requestId":"` + id + `","state":"` + state + `","workspaceId":"ws","action":"team-rename"}}}`
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	session := &cliMemoryStore{present: true, credential: userauth.Credential{SessionID: "fixture-session", AccessToken: "fixture-access", RefreshToken: "fixture-refresh", TokenType: "Bearer", ExpiresAt: time.Now().Add(time.Hour)}}
	url := "https://staging.v2.app.riido.io/oauth/cli/organization?request=" + id
	service, err := standalonecli.New(standalonecli.Config{APIOrigin: "https://monolith.api.riido.io", Store: session, HTTPClient: client, OnApprovalWait: func() {
		t.Fatal("unexpected authorization wait on a workspace page")
	}, OpenBrowser: func(_ context.Context, address string) error {
		opens++
		if address != url {
			t.Fatal(address)
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	run := func(command, want string) string {
		t.Helper()
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
		if e := runWorkspace(h.io, strings.Fields(command)); e != nil || !strings.Contains(h.stdout.String(), want) {
			t.Fatal(e, h.stderr.String(), h.stdout.String())
		}
		return h.stdout.String()
	}
	const cmd = "admin-change team-rename --workspace ws --team-id team --name QA"
	run(cmd+" --json", url)
	text := run(cmd+" --profile staging --auth-origin desktop --no-input", "pending")
	got := replayFollowUp(t, strings.TrimSpace(text))
	if got.Value("--request-id") != id {
		t.Fatal("organization request changed")
	}
	if opens != 0 {
		t.Fatal("non-interactive approval opened a browser")
	}
	run(cmd, url)
	run("admin-status --request-id "+id+" --json", "applied")
	if calls != 4 || opens != 1 {
		t.Fatal(calls, opens)
	}
}

func TestOrganizationRejectsBeforeSession(t *testing.T) {
	for _, command := range []string{"admin-change workspace-delete", "admin-change team-delete --workspace ws", "admin-change workspace-delete --workspace ws --email x@test.local", "admin-change member-role --member-id m --role owner --workspace ws", "admin-change member-invite --workspace ws --role admin --email invalid", "admin-change team-create --workspace ws --team-key ../x --name QA", "admin-status --request-id bogus", "admin-change workspace-delete --workspace ws --name="} {
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
			t.Fatal("opened session for", command)
			return nil, nil
		}
		if runWorkspace(h.io, strings.Fields(command)) == nil {
			t.Fatal(command)
		}
	}
	h := newContextHarness(t, map[string]string{contextcli.EnvRunToken: "test-run"})
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
		t.Fatal("agent opened personal session")
		return nil, nil
	}
	if runWorkspace(h.io, strings.Fields("admin-change workspace-delete --workspace ws")) == nil {
		t.Fatal("accepted agent")
	}
}
