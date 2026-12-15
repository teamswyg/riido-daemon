package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/cliinstallation"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// Use the copyable part of the human hint under a conflicting default. Stop
// at session construction so neither credentials nor a browser are involved.
func replayDeviceHint(t *testing.T, view, action, method string, noInput bool) {
	t.Helper()
	start := cliinstallation.CommandName(currentInstallChannel()) + " auth " + action
	_, tail, ok := strings.Cut(view, start)
	if !ok || strings.Contains(view, "private.example") {
		t.Fatal(view)
	}
	args := strings.Fields(start)[2:]
	fields := strings.Fields(tail)
	for len(fields) > 0 && strings.HasPrefix(fields[0], "--") {
		flag := fields[0]
		args = append(args, flag)
		fields = fields[1:]
		if flag == "--profile" || flag == "--auth-origin" {
			if len(fields) == 0 {
				t.Fatal(view)
			}
			args = append(args, fields[0])
			fields = fields[1:]
		}
	}
	h := newContextHarness(t, map[string]string{"RIIDO_CLI_PROFILE": "production"})
	calls := 0
	h.io.userSession = func(a contextcli.Args) (*standalonecli.Service, error) {
		calls++
		if a.Profile != "staging" || a.AuthOrigin != method || !a.HasValue("--auth-origin") || a.NoInput != noInput ||
			a.Bool("--repair") != strings.Contains(action, "--repair") || a.Bool("--restart") != strings.Contains(action, "--restart") {
			t.Errorf("wrong device command: %q", args)
		}
		return nil, errors.New("stop before opening credentials")
	}
	_ = runAuth(h.io, args)
	if calls != 1 {
		t.Fatalf("unusable command: %q, stderr %s", args, h.stderr)
	}
}

func TestDeviceRecoveryHints(t *testing.T) {
	for _, method := range []string{"desktop", "browser"} {
		h := newContextHarness(t, map[string]string{})
		a, e := h.io.parseArgs([]string{"--profile", "staging", "--auth-origin", method, "--no-input"}, contextcli.ArgSpec{})
		if e != nil {
			t.Fatal(e)
		}
		a.APIOrigin = "https://private.example"
		link := func(code string) *contextcli.CLIError { return userLinkError(a, &userauth.DeviceLinkError{Code: code}) }
		repair := func(code string) *contextcli.CLIError {
			return userRepairError(a, &userauth.InstallationRepairError{Code: code})
		}
		transfer := func(code string) *contextcli.CLIError {
			return userTransferError(a, &userauth.DeviceLinkError{Code: code})
		}
		for _, tc := range []struct {
			name    string
			err     *contextcli.CLIError
			action  string
			noInput bool
		}{
			{"link-expired", link("LINK_APPROVAL_EXPIRED"), "link --restart", false},
			{"link-approval", link("LINK_APPROVAL_REQUIRED"), "link", false},
			{"link-status", link("LINK_RESTART_NOT_REQUIRED"), "link", true},
			{"link-limit", link("LINK_RATE_LIMITED"), "link", true},
			{"repair-approval", repair("REPAIR_APPROVAL_REQUIRED"), "repair", false},
			{"repair-expired", repair("REPAIR_APPROVAL_EXPIRED"), "repair --restart", false},
			{"repair-rejected", repair("REPAIR_CONSENT_REJECTED"), "repair --restart", false},
			{"repair-window", repair("REPAIR_RECOVERY_EXPIRED"), "repair --restart", false},
			{"repair-busy", repair("REPAIR_IN_PROGRESS"), "repair", true},
			{"repair-limit", repair("REPAIR_RATE_LIMITED"), "repair", true},
			{"transfer-start", transfer("TRANSFER_NO_REQUEST"), "transfer", false},
			{"transfer-repair", transfer("TRANSFER_NO_REPAIR"), "transfer --repair", false},
			{"transfer-busy", transfer("TRANSFER_ACTIVE"), "transfer --repair", true},
			{"transfer-limit", transfer("LINK_RATE_LIMITED"), "transfer", true},
			{"transfer-transport", transfer("LINK_HTTP_ERROR"), "transfer", true},
			{"transfer-recovery", userTransferError(a, &userauth.InstallationRepairError{}), "transfer --repair", true},
		} {
			t.Run(method+"/"+tc.name, func(t *testing.T) {
				replayDeviceHint(t, tc.err.NextAction, tc.action, method, tc.noInput)
			})
		}
		for _, state := range []string{"expired", "rejected", "proof_stopped"} {
			var b bytes.Buffer
			printTransferStatus(&b, a, state)
			action := "transfer --repair --restart"
			if state == "proof_stopped" {
				action = "transfer --repair"
			}
			replayDeviceHint(t, b.String(), action, method, false)
		}
	}
}

func TestDeviceRecoveryRejectsUnattendedRestart(t *testing.T) {
	for _, command := range []string{"link", "repair", "transfer --repair"} {
		h := newContextHarness(t, map[string]string{})
		h.io.userSession = func(a contextcli.Args) (*standalonecli.Service, error) {
			t.Fatal("opened credentials for unattended restart")
			return nil, nil
		}
		args := strings.Fields(command + " --restart --no-input --profile staging --auth-origin desktop")
		if runAuth(h.io, args) == nil {
			t.Fatal("accepted unattended restart")
		}
		replayDeviceHint(t, h.stderr.String(), command+" --restart", "desktop", false)

		agent := newContextHarness(t, map[string]string{"RIIDO_RUN_TOKEN": testRunCapability})
		agent.io.userSession = h.io.userSession
		if runAuth(agent.io, strings.Fields(command)) == nil || !strings.Contains(agent.stderr.String(), "PERMISSION_DENIED") || strings.Contains(agent.stderr.String(), testRunCapability) {
			t.Fatal(agent.stderr)
		}
	}
}

func TestDeviceRecoveryPreservesRepairOnTransportFailure(t *testing.T) {
	h := newContextHarness(t, map[string]string{})
	h.io.userSession = func(a contextcli.Args) (*standalonecli.Service, error) {
		return nil, &userauth.DeviceLinkError{Code: "LINK_HTTP_ERROR"}
	}
	if runAuth(h.io, strings.Fields("transfer --repair --no-input --profile staging --auth-origin desktop")) == nil {
		t.Fatal("accepted failed transfer")
	}
	replayDeviceHint(t, h.stderr.String(), "transfer --repair", "desktop", true)
}

func TestDeviceRecoveryMachineHints(t *testing.T) {
	a := contextcli.Args{Options: contextcli.Options{JSON: true, Profile: "staging", AuthOrigin: "desktop", NoInput: true}}
	for _, err := range []*contextcli.CLIError{
		userLinkError(a, &userauth.DeviceLinkError{Code: "LINK_APPROVAL_EXPIRED"}),
		userRepairError(a, &userauth.InstallationRepairError{Code: "REPAIR_APPROVAL_REQUIRED"}),
		userTransferError(a, &userauth.DeviceLinkError{Code: "TRANSFER_NO_REPAIR"}),
		userTransferError(a, &userauth.DeviceLinkError{Code: "LINK_HTTP_ERROR"}),
	} {
		if !strings.Contains(err.NextAction, "riido auth ") || strings.Contains(err.NextAction, "--profile") || strings.Contains(err.NextAction, "--auth-origin") {
			t.Fatal(err.NextAction)
		}
	}
	a.JSON = false
	a.Profile = "staging;echo private.example"
	a.AuthOrigin = "desktop;echo private.example"
	if got := deviceApproval(a, "auth link"); got != "riido auth link" {
		t.Fatal(got)
	}
}
