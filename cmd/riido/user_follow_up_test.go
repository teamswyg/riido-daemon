package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/clicompletion"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

// Parse exactly the line a person would copy in a new invocation. A different
// default and a stop before authentication make a dropped selector observable.
func replayFollowUp(t *testing.T, line string) contextcli.Args {
	t.Helper()
	start := strings.Index(line, "riido ")
	if start < 0 {
		t.Fatalf("no follow-up command in %q", line)
	}
	argv := clicompletion.ShellWords(line[start:])
	if len(argv) < 3 {
		t.Fatalf("incomplete command: %q", line)
	}
	h := newContextHarness(t, map[string]string{"RIIDO_CLI_PROFILE": "production"})
	var got contextcli.Args
	h.io.userSession = func(a contextcli.Args) (*standalonecli.Service, error) {
		got = a
		return nil, errors.New("test stops before authentication")
	}
	switch argv[0] {
	case "resource":
		_ = runResource(h.io, argv[1:])
	case "work":
		_ = runWork(h.io, argv[1:])
	case "backlog":
		if argv[1] != "list" {
			t.Fatalf("expected a read-only backlog list in %q", line)
		}
		_ = runBacklog(h.io, argv[1:])
	case "workspace":
		_ = runWorkspace(h.io, argv[1:])
	default:
		t.Fatalf("unexpected command: %q", line)
	}
	if got.Profile != "staging" || got.APIOrigin != "https://monolith.api.riido.io" || got.AuthOrigin != "desktop" || !got.NoInput {
		t.Fatalf("follow-up %q selected profile=%q origin=%q auth=%q no-input=%v", line, got.Profile, got.APIOrigin, got.AuthOrigin, got.NoInput)
	}
	return got
}

func TestFollowUpApprovalReusesSelectedTarget(t *testing.T) {
	const file = "12345000-0000-4000-8000-000000009115"
	version := strings.Repeat("b", 64)
	svc := commentService(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"data":{"getCLIAttachment":{"id":%q,"title":"QA","fileName":"qa.txt","fileSize":39,"version":%q,"completed":false}}}`, file, version)
	})
	for _, status := range []bool{false, true} {
		h := newContextHarness(t, map[string]string{"RIIDO_CLI_PROFILE": "production"})
		h.io.userSession = func(a contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
		args := strings.Fields("delete --work work-one --team-id team-one --file-id " + file + " --profile staging --auth-origin desktop --no-input")
		if status {
			args = append(args, "--status", "--version", version)
		}
		if err := runResource(h.io, args); err != nil {
			t.Fatal(h.stderr.String())
		}
		lines := strings.Split(strings.TrimSpace(h.stdout.String()), "\n")
		got := replayFollowUp(t, lines[len(lines)-1])
		if got.Bool("--status") != status || got.Bool("--confirm") == status || got.Value("--version") != version || got.Value("--work") != "work-one" || got.Value("--team-id") != "team-one" || got.Value("--file-id") != file {
			t.Fatal("attachment or decision changed")
		}
	}
}

func TestFollowUpReplaysDeletionReceiptAndPagination(t *testing.T) {
	h := newContextHarness(t, map[string]string{"RIIDO_CLI_PROFILE": "staging"})
	a, err := h.io.parseArgs([]string{"--auth-origin", "desktop", "--no-input", "--workspace", "ws-1"}, contextcli.ArgSpec{UseWorkspace: true})
	if err != nil {
		t.Fatal(err)
	}
	version := strings.Repeat("a", 64)
	for _, status := range []bool{false, true} {
		const id = "--opaque-target"
		got := replayFollowUp(t, deletionFollowUp(a, id, version, status))
		if len(got.Positionals) != 1 || got.Positionals[0] != id || got.Workspace != "ws-1" || got.Value("--version") != version || got.Bool("--status") != status {
			t.Fatal("deletion target or action changed")
		}
	}
	var out bytes.Buffer
	printWorkBatch(&out, a, standalonecli.WorkBatchResult{WorkspaceID: "ws-1", TeamID: "team-one", Action: "archive", Count: 1, Items: []standalonecli.WorkBatchItem{{ID: "work-one", Status: "unconfirmed", RequestKey: "req-one"}}})
	got := replayFollowUp(t, strings.TrimSpace(out.String()))
	if got.Value("--idempotency-key") != "req-one" || got.Value("--team-id") != "team-one" || got.Workspace != "ws-1" {
		t.Fatal("receipt key or target changed")
	}
	out.Reset()
	next := "bmV4dA"
	renderWorkspaces(&out, a, &userapi.WorkspaceList{Limit: 7, NextCursor: &next})
	got = replayFollowUp(t, strings.TrimSpace(out.String()))
	if got.Value("--cursor") != next || got.Value("--limit") != "7" {
		t.Fatal("cursor or limit changed")
	}
}

func TestFollowUpUsesInstalledCommandAndOnlyKnownSelectors(t *testing.T) {
	h := newContextHarness(t, nil)
	a, err := h.io.parseArgs([]string{"--profile", "production", "--auth-origin", "browser"}, contextcli.ArgSpec{})
	if err != nil {
		t.Fatal(err)
	}
	a.APIOrigin = "https://private.example.test"
	if got := followUpForChannel("staging", a, "workspace list"); got != "riido-staging workspace list --profile production --auth-origin browser" {
		t.Fatal(got)
	}
	a.Profile = "unexpected"
	a.AuthOrigin = "invalid"
	if got := followUpForChannel("", a, "workspace list"); got != "riido workspace list" {
		t.Fatal(got)
	}
}

func TestUnconfirmedWorkReceiptKeepsSelectorsAndStopsAutomaticReplay(t *testing.T) {
	for _, jsonOut := range []bool{false, true} {
		h := newContextHarness(t, map[string]string{"RIIDO_CLI_PROFILE": "staging"})
		a, e := h.io.parseArgs([]string{"--auth-origin", "desktop", "--no-input", "--workspace", "ws-1"}, contextcli.ArgSpec{UseWorkspace: true})
		if e != nil {
			t.Fatal(e)
		}
		a.JSON = jsonOut
		action := workReceiptFollowUp(a, a.Workspace, "team-one", "request-01")
		env := contextcli.FailureEnvelope("test-id", unconfirmedChange("unconfirmed", action))
		if env.Data != nil || env.Error == nil || env.Error.Retryable || env.Error.Code != contextcli.CodeUnavailable {
			t.Fatal("unconfirmed write must not invite blind replay")
		}
		got := replayFollowUp(t, env.Error.NextAction)
		if got.JSON != jsonOut || got.Workspace != "ws-1" || got.Value("--team-id") != "team-one" || got.Value("--idempotency-key") != "request-01" {
			t.Fatalf("lost receipt or output options: %s", env.Error.NextAction)
		}
	}
}
