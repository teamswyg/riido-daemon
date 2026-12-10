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

func TestWorkspaceBillingReadAndConfirmation(t *testing.T) {
	const root = "https://staging.v2.app.riido.io/ws/settings/workspace/"
	const payload = `{"workspaceId":"ws","subscription":{"plan":"business","trial":true,"interval":1,"nextRenewalDate":"2027-01-11T00:00:00Z","nextPlan":"pro"},"latestInvoice":{"status":"success","currency":"KRW","amount":9000,"billingEmail":"private@example.test"},"upcoming":[{"currency":"KRW","total":8000}]}`
	response := payload
	var opened string
	calls := 0
	client := &http.Client{Transport: threadCLITransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var req struct {
			Query     string
			Variables map[string]string
		}
		if r.URL.String() != "https://monolith.api.riido.io/graphql" || r.Header.Get("Authorization") != "Bearer fixture-access" || json.NewDecoder(r.Body).Decode(&req) != nil || !strings.HasPrefix(req.Query, "query CLIBilling(") || req.Variables["workspace"] != "ws" || strings.Contains(req.Query, "billingEmail") {
			t.Fatal("unexpected billing request")
		}
		body := `{"data":{"getCLIBilling":` + response + `}}`
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	store := &cliMemoryStore{present: true, credential: userauth.Credential{SessionID: "fixture-session", AccessToken: "fixture-access", RefreshToken: "fixture-refresh", TokenType: "Bearer", ExpiresAt: time.Now().Add(time.Hour)}}
	service, err := standalonecli.New(standalonecli.Config{APIOrigin: "https://monolith.api.riido.io", Store: store, HTTPClient: client, OpenBrowser: func(_ context.Context, url string) error { opened = url; return nil }})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ flags, page, want string }{
		{"", "", "8000 KRW"},
		{"--open plans", "plans", "2027-01-11"},
		{"--open billing", "billing", "9000 KRW"},
		{"--open plans --json", "", "business"},
		{"--open billing --no-input", "", "business"},
	} {
		opened = ""
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
		err := runWorkspace(h.io, strings.Fields("billing --workspace ws "+tc.flags))
		out := h.stdout.String()
		if err != nil || !strings.Contains(out, tc.want) || !strings.Contains(out, root+"plans") || strings.Contains(out, "private@") {
			t.Fatal(tc, err, out)
		}
		if strings.Contains(tc.flags, "--json") {
			var envelope struct {
				Data struct {
					Opened      *bool
					WorkspaceID string
				}
			}
			if json.Unmarshal(h.stdout.Bytes(), &envelope) != nil || envelope.Data.Opened == nil || *envelope.Data.Opened || envelope.Data.WorkspaceID != "ws" {
				t.Fatal(out)
			}
		}
		if tc.page != "" && opened != root+tc.page || tc.page == "" && opened != "" {
			t.Fatal("unexpected page", opened)
		}
	}
	if calls != 5 {
		t.Fatal("expected a fresh read for each preview", calls)
	}
	for _, bad := range []string{strings.Replace(payload, `"ws"`, `"other"`, 1), strings.Replace(payload, "KRW", "KRW\\n", 1), `{"workspaceId":"ws"}`} {
		response, opened = bad, ""
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
		if runWorkspace(h.io, strings.Fields("billing --workspace ws --open plans")) == nil || opened != "" {
			t.Fatal("invalid response reached confirmation")
		}
	}
}

func TestWorkspaceBillingScope(t *testing.T) {
	for _, tc := range []struct {
		args  string
		agent bool
	}{
		{"billing --workspace ws --open https://example.org", false},
		{"billing --workspace ../ws", false},
		{"billing --workspace ws --open plans", true},
		{"billing --workspace ws cancel", false},
	} {
		env := map[string]string{}
		if tc.agent {
			env[contextcli.EnvRunToken] = "test-run"
		}
		h := newContextHarness(t, env)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
			t.Fatal("unexpected credential access")
			return nil, nil
		}
		if runWorkspace(h.io, strings.Fields(tc.args)) == nil {
			t.Fatal(tc)
		}
	}
}
