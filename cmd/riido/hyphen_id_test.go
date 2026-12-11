package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

const hyphenID = "-Aa0_bC-123dE45fG6789"

func TestPersonalHyphenIDPreservesArguments(t *testing.T) {
	spec := contextcli.ArgSpec{MaxPositionals: 1, Values: []string{"--team-id"}}
	h := newContextHarness(t, nil)
	for _, raw := range [][]string{
		{hyphenID, "--team-id", "team", "--json"},
		{"--team-id", "team", hyphenID, "--json"},
		{"--team-id", "team", "--json", "--", hyphenID},
	} {
		args, err := h.io.parseArgs(raw, spec)
		if err != nil || !args.JSON || args.Value("--team-id") != "team" || !slices.Equal(args.Positionals, []string{hyphenID}) {
			t.Fatalf("parsed %q as %+v, %v", raw, args, err)
		}
	}
	double := "--" + hyphenID[2:]
	args, err := h.io.parseArgs([]string{"--", double}, spec)
	if err != nil || !slices.Equal(args.Positionals, []string{double}) {
		t.Fatalf("explicit terminator failed: %+v %v", args, err)
	}
	for _, raw := range [][]string{
		{double},
		{"-x"},
		{"--unknown"},
		{hyphenID + "x"},
		{hyphenID[:20]},
		{hyphenID[:20] + "/"},
		{hyphenID + "=value"},
		{hyphenID, "extra"},
		{hyphenID, "--unknown"},
	} {
		if _, e := h.io.parseArgs(raw, spec); e == nil || e.Code != contextcli.CodeUsage {
			t.Errorf("expected usage error for %q: %v", raw, e)
		}
	}
	for _, raw := range [][]string{{hyphenID, "--token=synthetic"}, {"--", hyphenID, "--api-key", "synthetic"}} {
		if _, e := h.io.parseArgs(raw, spec); e == nil || e.Code != contextcli.CodeSecretInArgv {
			t.Error("secret preflight changed")
		}
	}
	agent := newContextHarness(t, agentVars())
	if _, e := agent.io.parseArgs([]string{hyphenID}, spec); e == nil || e.Code != contextcli.CodeUsage {
		t.Errorf("unexpected change to agent parsing: %v", e)
	}
}

func TestPersonalHyphenIDPreviewsStayLocal(t *testing.T) {
	for name, run := range map[string]func(contextIO) error{
		"work": func(c contextIO) error {
			return runWork(c, []string{"update", hyphenID, "--workspace", "workspace1", "--team-id", "team1", "--title", "test", "--dry-run", "--json"})
		},
		"document": func(c contextIO) error {
			return runDocument(c, []string{"edit", hyphenID, "--kind", "backlog", "--workspace", "workspace1", "--team-id", "team1", "--expected-revision", strings.Repeat("a", 64), "--description", "test", "--dry-run", "--json"})
		},
	} {
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
			t.Fatal("preview tried to open credentials")
			return nil, nil
		}
		if err := run(h.io); err != nil || !strings.Contains(h.stdout.String(), hyphenID) || len(h.daemon.requests) != 0 {
			t.Errorf("%s preview did not preserve ID: %v %s", name, err, h.stdout.String())
		}
	}
}
