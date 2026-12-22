package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// Stop before credential access. Reparse the suggested command with production
// as the default to catch a lost selector even when login itself would succeed.
func TestUserCommandLoginRecovery(t *testing.T) {
	const scope = " --workspace workspace-one --team-id team-one"
	cases := []struct {
		name    string
		run     func(contextIO, []string) error
		command string
	}{
		{"batch", runWork, "batch archive --targets RD-22,RD-23 --idempotency-key batch-secret --dry-run" + scope},
		{"receipt", runWork, "receipt --idempotency-key receipt-secret" + scope},
		{"list", runWork, "list" + scope},
		{"detail", runWork, "get RD-22" + scope},
		{"edit", runWork, "update RD-22 --title private-text --idempotency-key edit-secret" + scope},
		{"trash", runWork, "delete-preview task-one --workspace workspace-one"},
		{"comments", runComment, "add --work task-one --team-id team-one --body private-text --idempotency-key comment-secret --dry-run"},
		{"attachment", runResource, "list --work task-one --team-id team-one"},
		{"meeting", runMeeting, "list" + scope},
		{"document", runDocument, "history document-one" + scope},
		{"inbox", runInbox, "mentions --workspace workspace-one"},
		{"subscription", runInbox, "subscription task-one" + scope},
		{"organization", runWorkspace, "admin-access" + scope},
		{"billing", runWorkspace, "billing --workspace workspace-one"},
		{"integration", runWorkspace, "integration github --workspace workspace-one"},
		{"dashboard", runWorkspace, "dashboard --from 2026-12-01 --through 2026-12-07" + scope},
		{"execution", runAgents, "start agent-one --work RD-22 --message private-text --idempotency-key run-secret --dry-run" + scope},
	}
	for _, tc := range cases {
		for _, method := range []string{"browser", "desktop"} {
			t.Run(tc.name+"/"+method, func(t *testing.T) {
				h := newContextHarness(t, map[string]string{"RIIDO_CLI_PROFILE": "production"})
				var calls int
				h.io.userSession = func(a contextcli.Args) (*standalonecli.Service, error) {
					calls++
					if a.Profile != "staging" || a.AuthOrigin != method || !a.NoInput {
						t.Fatal("wrong initial selection")
					}
					return nil, userauth.ErrNotAuthenticated
				}
				raw := strings.Fields(tc.command + " --profile staging --auth-origin " + method + " --no-input")
				if code := exitCodeOf(t, tc.run(h.io, raw)); code != 3 || calls != 1 || h.stdout.Len() != 0 {
					t.Fatalf("exit %d, calls %d: %s", code, calls, h.stderr)
				}
				_, after, ok := strings.Cut(h.stderr.String(), "다음 조치: ")
				hint, _, _ := strings.Cut(after, "\n")
				if !ok || hint != "riido auth login --"+method+" --profile staging" || strings.Contains(h.stderr.String(), "private-text") || strings.Contains(h.stderr.String(), "-secret") {
					t.Fatal(h.stderr.String())
				}
				if got := replayAccountHint(t, hint, "auth login"); got.AuthOrigin != method || got.NoInput {
					t.Fatal("changed login method or unattended login")
				}
			})
		}
	}
}

func TestWorkBatchLoginRecoveryAfterGraphQLRejection(t *testing.T) {
	for _, machine := range []bool{false, true} {
		t.Run(fmt.Sprintf("json=%t", machine), func(t *testing.T) {
			var reads atomic.Int32
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Query string }
				if r.URL.Path != "/graphql" || json.NewDecoder(r.Body).Decode(&req) != nil || !strings.Contains(req.Query, "getMyAccountInfo") || !strings.HasPrefix(strings.TrimSpace(req.Query), "query") {
					t.Error("unexpected refresh or mutation")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				reads.Add(1)
				fmt.Fprint(w, `{"errors":[{"message":"private detail","extensions":{"code":"authentication_required"}}]}`)
			}))
			defer api.Close()
			s := &cliMemoryStore{present: true, credential: userauth.Credential{TokenType: "Bearer", AccessToken: "fixture-read", RefreshToken: "fixture-refresh", SessionID: "session-one", ExpiresAt: time.Now().Add(time.Hour)}}
			h := newContextHarness(t, map[string]string{"RIIDO_CLI_PROFILE": "staging"})
			dir := t.TempDir()
			h.io.configDir = func() (string, error) { return dir, nil }
			if err := runConfig(h.io, []string{"set", "auth_origin", "desktop", "--profile", "staging"}); err != nil {
				t.Fatal(err)
			}
			h.stdout.Reset()
			h.stderr.Reset()
			h.io.userSession = func(a contextcli.Args) (*standalonecli.Service, error) {
				if a.Profile != "staging" || a.AuthOrigin != "desktop" {
					t.Fatalf("selectors: %q %q", a.Profile, a.AuthOrigin)
				}
				return standalonecli.New(standalonecli.Config{APIOrigin: api.URL, AuthOrigin: a.AuthOrigin, Store: s})
			}
			args := strings.Fields("batch archive --targets RD-22,RD-23 --idempotency-key batch-secret --workspace workspace-one --team-id team-one --no-input --dry-run")
			if machine {
				args = append(args, "--json")
			}
			code := exitCodeOf(t, runWork(h.io, args))
			if code != 3 || reads.Load() != 1 || s.confirmCalls != 0 || s.legacyConfirms != 0 {
				t.Fatalf("exit %d, reads %d: %s %s", code, reads.Load(), h.stdout, h.stderr)
			}
			if machine {
				var env contextcli.Envelope
				if json.Unmarshal(h.stdout.Bytes(), &env) != nil || env.Error == nil || env.Error.NextAction != "riido auth login" || h.stderr.Len() != 0 {
					t.Fatal("JSON contract changed", h.stdout, h.stderr)
				}
			} else if !strings.Contains(h.stderr.String(), "riido auth login --desktop --profile staging") {
				t.Fatal(h.stderr.String())
			}
			for _, private := range []string{"batch-secret", "private detail", "fixture-read", "fixture-refresh", api.URL} {
				if strings.Contains(h.stderr.String()+h.stdout.String(), private) {
					t.Fatal("unexpected private value")
				}
			}
		})
	}
}

func TestUserCommandLoginRecoveryThroughDomainErrors(t *testing.T) {
	args := contextcli.Args{Options: contextcli.Options{Profile: "staging", AuthOrigin: "desktop", NoInput: true}}
	for name, classify := range map[string]func(contextcli.Args, error) *contextcli.CLIError{
		"agent": agentExecutionError, "read": userCPReadError, "job": jobCommandError,
		"document": documentChangeError, "transfer": userTransferError,
		"link": userLinkError, "repair": userRepairError,
	} {
		t.Run(name, func(t *testing.T) {
			if got := classify(args, userauth.ErrNotAuthenticated); got.NextAction != "riido auth login --desktop --profile staging" {
				t.Fatal(got.NextAction)
			}
			if got := classify(args, standalonecli.ErrDesktopUnavailable); !strings.Contains(got.NextAction, "riido auth login --browser --profile staging") || strings.Contains(got.NextAction, "--desktop") {
				t.Fatal(got.NextAction)
			}
			if got := classify(args, standalonecli.ErrWriteRefreshRequired); got.Code != contextcli.CodeAuthRequired || strings.Contains(got.NextAction, "auth login") || !strings.Contains(got.NextAction, "같은 요청 키") {
				t.Fatal(got.NextAction)
			}
		})
	}
}
