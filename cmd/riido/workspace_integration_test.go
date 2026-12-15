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

func TestWorkspaceIntegrationStatusAndTrustedSettingsURL(t *testing.T) {
	const root = "https://staging.v2.app.riido.io/ws/settings/workspace/integrations/"
	var provider, status, opened string
	calls := 0
	client := &http.Client{Transport: threadCLITransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var req struct {
			Query     string
			Variables map[string]string
		}
		if r.URL.String() != "https://monolith.api.riido.io/graphql" || r.Header.Get("Authorization") != "Bearer fixture-access" || json.NewDecoder(r.Body).Decode(&req) != nil || !strings.Contains(req.Query, "getCLIIntegrationStatus(") || req.Variables["workspace"] != "ws" || req.Variables["provider"] != provider {
			t.Fatal("unexpected integration request")
		}
		data := `{"data":{"getCLIIntegrationStatus":"` + status + `"}}`
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	store := &cliMemoryStore{present: true, credential: userauth.Credential{SessionID: "fixture-session", AccessToken: "fixture-access", RefreshToken: "fixture-refresh", TokenType: "Bearer", ExpiresAt: time.Now().Add(time.Hour)}}
	service, err := standalonecli.New(standalonecli.Config{APIOrigin: "https://monolith.api.riido.io", Store: store, HTTPClient: client, OnApprovalWait: func() {
		t.Fatal("unexpected authorization wait on a workspace page")
	}, OpenBrowser: func(_ context.Context, url string) error { opened = url; return nil }})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		provider, status, flags string
		open                    bool
	}{
		{"github", "connected", "--open", true},
		{"figma", "update", "--open --json", false},
		{"slack", "disconnected", "--open --no-input", false},
		{"google-calendar", "error", "--json", false},
	} {
		provider, status, opened = tc.provider, tc.status, ""
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
		if err := runWorkspace(h.io, strings.Fields("integration "+provider+" --workspace ws "+tc.flags)); err != nil || !strings.Contains(h.stdout.String(), root+provider) {
			t.Fatal(provider, err, h.stdout.String())
		}
		if tc.open && opened != root+provider || !tc.open && opened != "" {
			t.Fatal("unexpected browser navigation", opened)
		}
	}
	if calls != 4 {
		t.Fatal(calls)
	}
	status, opened = "unexpected-secret", ""
	h := newContextHarness(t, nil)
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
	if err := runWorkspace(h.io, strings.Fields("integration google-calendar --workspace ws --open")); err == nil || opened != "" || strings.Contains(h.stdout.String()+h.stderr.String(), status) {
		t.Fatal("accepted or disclosed an invalid status")
	}
}

func TestWorkspaceIntegrationRejectsUnknownRoutesAndAgent(t *testing.T) {
	for _, tc := range []struct {
		command string
		agent   bool
	}{
		{"integration github --workspace ../ws", false},
		{"integration https://example.org --workspace ws", false},
		{"integration slack --workspace ws --open", true},
	} {
		env := map[string]string{}
		if tc.agent {
			env[contextcli.EnvRunToken] = "test-run"
		}
		h := newContextHarness(t, env)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
			t.Fatal("unexpected personal session")
			return nil, nil
		}
		if runWorkspace(h.io, strings.Fields(tc.command)) == nil {
			t.Fatal(tc.command)
		}
	}
}
