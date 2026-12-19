package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// Replay the line meant for a person under a different default, stopping
// before any credential lookup, browser launch or server call.
func replayAccountHint(t *testing.T, view, prefix string) contextcli.Args {
	t.Helper()
	var words []string
	for line := range strings.SplitSeq(view, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "riido "+prefix+" ") {
			words = strings.Fields(line)[1:]
			break
		}
	}
	if len(words) < 2 {
		t.Fatalf("no complete %q command in %q", prefix, view)
	}
	h := newContextHarness(t, map[string]string{"RIIDO_CLI_PROFILE": "production"})
	var got contextcli.Args
	h.io.userSession = func(a contextcli.Args) (*standalonecli.Service, error) {
		got = a
		return nil, errors.New("stop before authentication")
	}
	switch words[0] {
	case "workspace":
		_ = runWorkspace(h.io, words[1:])
	case "whoami":
		_ = h.io.runUserWhoami(words[1:])
	case "auth":
		_ = runAuth(h.io, words[1:])
	default:
		t.Fatalf("unexpected command: %q", words)
	}
	if got.Profile != "staging" || got.APIOrigin != "https://monolith.api.riido.io" {
		t.Fatalf("wrong account target: %q %q, command %q, error %s", got.Profile, got.APIOrigin, words, h.stderr)
	}
	return got
}

func TestAccountHintsKeepSelectedProfileAndMethod(t *testing.T) {
	for _, method := range []string{"desktop", "browser"} {
		t.Run(method, func(t *testing.T) {
			args := contextcli.Args{Options: contextcli.Options{Profile: "staging", AuthOrigin: method, NoInput: true}}
			term := cliui.Terminal{Interactive: true, Width: 60}
			var buf bytes.Buffer
			renderLoginResult(&buf, term, standalonecli.LoginResult{Profile: args.Profile, AuthOrigin: method})
			if got := replayAccountHint(t, buf.String(), "workspace list"); got.AuthOrigin != method || got.NoInput {
				t.Fatalf("after login: %q", buf.String())
			}
			buf.Reset()
			status := standalonecli.Status{AuthOrigin: method, CredentialPresent: true}
			renderUserAuthStatus(&buf, term, status, args)
			if got := replayAccountHint(t, buf.String(), "whoami"); got.AuthOrigin != method || !got.NoInput {
				t.Fatalf("stored account: %q", buf.String())
			}
			buf.Reset()
			status.CredentialPresent = false
			renderUserAuthStatus(&buf, term, status, args)
			if got := replayAccountHint(t, buf.String(), "auth login"); got.AuthOrigin != method || got.NoInput || got.HasValue("--auth-origin") || !got.Bool("--"+method) {
				t.Fatalf("interactive login: %q", buf.String())
			}
		})
	}
}

func TestAccountHintsOnExpiredSessionAndNoInputLogin(t *testing.T) {
	h := newContextHarness(t, map[string]string{"RIIDO_CLI_PROFILE": "production"})
	calls := 0
	h.io.userSession = func(a contextcli.Args) (*standalonecli.Service, error) {
		calls++
		return nil, userauth.ErrNotAuthenticated
	}
	raw := strings.Fields("--profile staging --auth-origin desktop --no-input")
	if exitCodeOf(t, h.io.runUserWhoami(raw)) != 3 || calls != 1 {
		t.Fatal("expected authentication failure")
	}
	login := "riido auth login --desktop --profile staging"
	if !strings.Contains(h.stderr.String(), login) {
		t.Fatalf("lost selection: %s", h.stderr)
	}
	if got := replayAccountHint(t, login, "auth login"); got.AuthOrigin != "desktop" || got.NoInput {
		t.Fatal("bad login hint")
	}
	h.stderr.Reset()
	if exitCodeOf(t, runAuth(h.io, strings.Fields("login --desktop --profile staging --no-input"))) != 3 || calls != 1 || !strings.Contains(h.stderr.String(), login) {
		t.Fatalf("unattended login should only explain manual login: %d %s", calls, h.stderr)
	}
	h.stderr.Reset()
	if exitCodeOf(t, runWorkspace(h.io, append([]string{"list"}, raw...))) != 3 || !strings.Contains(h.stderr.String(), login) {
		t.Fatalf("workspace list: %s", h.stderr)
	}
}

func TestAccountHintsPreserveFallbackAndMachineContract(t *testing.T) {
	args := contextcli.Args{Options: contextcli.Options{Profile: "staging", AuthOrigin: "desktop", APIOrigin: "https://private.invalid", NoInput: true}}
	fallback := userAuthErrorFor(args, standalonecli.ErrDesktopUnavailable).NextAction
	if !strings.Contains(fallback, "riido auth login --browser --profile staging") || strings.Contains(fallback, "--desktop") {
		t.Fatalf("bad fallback: %s", fallback)
	}
	args.JSON = true
	for _, err := range []error{standalonecli.ErrDesktopUnavailable, userauth.ErrNotAuthenticated, userauth.ErrConfirmationCancelled, userauth.ErrStoreLocked, userauth.ErrLoggedOut} {
		if userAuthErrorFor(args, err).NextAction != userAuthErrorFor(contextcli.Args{Options: contextcli.Options{NoInput: args.NoInput}}, err).NextAction {
			t.Fatalf("changed JSON hint for %v", err)
		}
	}
	args.JSON = false
	args.Profile = "staging; echo unsafe"
	args.AuthOrigin = "desktop; echo unsafe"
	if got := loginFollowUp(args); got != "riido auth login" {
		t.Fatalf("unsafe hint: %s", got)
	}
}

func TestAccountHintsAfterPreferenceConflict(t *testing.T) {
	var buf bytes.Buffer
	renderLoginResult(&buf, cliui.Terminal{Interactive: true}, standalonecli.LoginResult{
		Profile: "staging", AuthOrigin: "desktop", Warnings: []string{"auth_origin_selection_not_saved"}, NextAction: "original machine hint",
	})
	if got := replayAccountHint(t, buf.String(), "whoami"); got.AuthOrigin != "desktop" || strings.Contains(buf.String(), "workspace list") || strings.Contains(buf.String(), "original machine hint") || !strings.Contains(buf.String(), "auth_origin_selection_not_saved") {
		t.Fatalf("lost preference conflict: %s", buf.String())
	}
}

func TestAccountHintsCorrectLoginFlagWithoutOpeningSession(t *testing.T) {
	h := newContextHarness(t, map[string]string{})
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
		t.Fatal("invalid login flags opened a session")
		return nil, nil
	}
	if runAuth(h.io, strings.Fields("login --profile staging --auth-origin desktop")) == nil || !strings.Contains(h.stderr.String(), "riido auth login --desktop --profile staging") {
		t.Fatalf("wrong login correction: %s", h.stderr)
	}
}
