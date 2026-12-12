package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestDocumentChangeErrorRecovery(t *testing.T) {
	for _, tc := range []struct {
		reason string
		code   contextcli.ErrorCode
		hint   string
	}{
		{"WORK_CHANGE_CONFLICT", contextcli.CodeConflict, "document get"},
		{"WORK_CHANGE_DENIED", contextcli.CodePermissionDenied, "권한"},
		{"WORK_CHANGE_INVALID", contextcli.CodeUsage, "버전"},
		{"WORK_CHANGE_UNCONFIRMED", contextcli.CodeUnavailable, "--idempotency-key"},
	} {
		got := documentChangeError(contextcli.Args{}, fmt.Errorf("change: %w", &userauth.Error{Code: tc.reason}))
		if got.Code != tc.code || !strings.Contains(got.NextAction, tc.hint) {
			t.Errorf("%s: unexpected recovery %+v", tc.reason, got)
		}
	}
}

func TestDocumentReadAndHistory(t *testing.T) {
	calls := 0
	svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer fixture-access" {
			t.Error("missing login")
		}
		if r.Method == http.MethodGet {
			if r.URL.Path == "/teams/team-a/documents/component/-12345678901234567890/body" {
				fmt.Fprintf(w, `{"success":true,"team_id":"team-a","resource_id":"-12345678901234567890","resource_type":"component","document_id":"doc-a","content":"goal body","revision":"%s"}`, strings.Repeat("a", 64))
				return
			}
			if r.URL.Path != "/teams/team-a/documents/backlog/backlog-a/body" {
				t.Error(r.URL.Path)
			}
			fmt.Fprintf(w, `{"success":true,"team_id":"team-a","resource_id":"backlog-a","resource_type":"backlog","document_id":"doc-a","content":"","revision":"%s"}`, strings.Repeat("b", 64))
			return
		}
		var req struct {
			Query     string
			Variables map[string]any
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || !strings.Contains(req.Query, "getCLIDocumentHistory(") || req.Variables["document"] != "doc-a" || req.Variables["team"] != "team-a" || req.Variables["workspace"] != "ws" {
			t.Error(req)
		}
		if req.Variables["version"] == "ver-a" {
			fmt.Fprint(w, `{"data":{"getCLIDocumentHistory":{"items":[{"id":"ver-a","createdAt":"time","versionNumber":4,"html":"<p>본문</p>"}],"nextPage":null}}}`)
			return
		}
		fmt.Fprint(w, `{"data":{"getCLIDocumentHistory":{"items":[{"id":"ver-a","createdAt":"time","versionNumber":4,"html":null}],"nextPage":2}}}`)
	})
	for _, tc := range []struct{ args, want string }{
		{"get -12345678901234567890 --kind component --team-id team-a", "goal body"},
		{"get backlog-a --kind backlog --team-id team-a", "doc-a"},
		{"history doc-a --team-id team-a --workspace ws --limit 1", "ver-a"},
		{"version doc-a --team-id team-a --workspace ws --version-id ver-a", "본문"},
		{"get ../other --kind meeting --team-id team-a", ""},
		{"version doc-a --team-id team-a --workspace ws", ""},
		{"history doc-a --team-id team-a --workspace ws --page 0", ""},
	} {
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
		before := calls
		err := runDocument(h.io, append(strings.Fields(tc.args), "--json"))
		if tc.want == "" {
			if err == nil || calls != before {
				t.Fatal(tc.args, err, calls)
			}
			continue
		}
		if err != nil || calls != before+1 || !strings.Contains(h.stdout.String(), tc.want) {
			t.Fatal(tc.args, err, h.stderr.String(), h.stdout.String())
		}
		agent := newContextHarness(t, map[string]string{contextcli.EnvRunToken: "test-run"})
		agent.io.userSession = h.io.userSession
		if runDocument(agent.io, strings.Fields(tc.args)) == nil || calls != before+1 {
			t.Fatal("agent accessed personal history")
		}
	}
}

func TestDocumentChangesStayLocalUntilConfirmed(t *testing.T) {
	file := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(file, []byte("민감한 본문"), 0o600); err != nil {
		t.Fatal(err)
	}
	rev := strings.Repeat("a", 64)
	for _, tc := range []struct{ cmd, kind, flags, want string }{
		{"edit", "backlog", "--file " + file, "bytes"},
		{"edit", "intake", "--description 초안", "bytes"},
		{"edit", "meeting", "--description 안건", "bytes"},
		{"edit", "intake", "--clear", "clear"},
		{"edit", "intake", "--file " + file + " --clear", ""},
		{"edit", "component", "--description 금지", ""},
		{"edit", "backlog", "--description 본문 --confirm", ""},
		{"restore", "component", "--version-id v1", "v1"},
		{"restore", "meeting", "--version-id v1 --dry-run", "v1"},
		{"restore", "meeting", "--version-id v1 --confirm --dry-run --idempotency-key a", ""},
		{"restore", "backlog", "", ""},
		{"restore", "intake", "--version-id ../other", ""},
	} {
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
			t.Fatal("unexpected credential access")
			return nil, nil
		}
		args := append([]string{tc.cmd, "doc", "--team-id", "team", "--workspace", "ws", "--kind", tc.kind, "--expected-revision", rev, "--json"}, strings.Fields(tc.flags)...)
		err := runDocument(h.io, args)
		if (err == nil) != (tc.want != "") || !strings.Contains(h.stdout.String(), tc.want) || strings.Contains(h.stdout.String(), "민감한 본문") || len(h.daemon.requests) != 0 {
			t.Fatalf("%v %v %v %v", tc, err, h.stdout.String(), h.stderr.String())
		}
		agent := newContextHarness(t, map[string]string{contextcli.EnvRunToken: "test-run"})
		agent.io.userSession = h.io.userSession
		if runDocument(agent.io, args) == nil {
			t.Fatal("agent reached personal writes")
		}
	}
}
