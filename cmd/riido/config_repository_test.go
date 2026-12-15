package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/cliconfig"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func TestRepositoryDefaultsRespectExplicitWorkspaceAndTeam(t *testing.T) {
	link := cliconfig.Profile{Workspace: "ws-a", Team: "team-a", Project: "project-a"}
	for _, tc := range []struct {
		name                    string
		args                    []string
		envTeam                 bool
		envWorkspace            bool
		wantWorkspace, wantTeam string
	}{
		{"repository", nil, false, false, "ws-a", "team-a"},
		{"different workspace", []string{"--workspace", "ws-b"}, false, false, "ws-b", ""},
		{"explicit team", []string{"--team-id", "other"}, false, false, "ws-a", "other"},
		{"explicit team and workspace", []string{"--workspace", "ws-b", "--team-id", "team-b"}, false, false, "ws-b", "team-b"},
		{"team environment", nil, true, false, "ws-a", "env-team"},
		{"workspace environment", nil, false, true, "env-workspace", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args, err := contextcli.ParseArgs(tc.args, contextcli.ArgSpec{Values: []string{"--team-id"}})
			if err != nil {
				t.Fatal(err)
			}
			r := cliconfig.Resolved{Workspace: "profile-workspace", Team: "profile-team", Sources: map[string]string{"workspace": "profile", "team": "profile"}}
			if tc.envTeam {
				r.Team, r.Sources["team"] = "env-team", "environment"
			}
			if tc.envWorkspace {
				r.Workspace, r.Sources["workspace"] = "env-workspace", "environment"
			}
			applyRepositoryDefaults(&r, link, args)
			if e := args.ApplyDefault("--workspace", r.Workspace); e != nil {
				t.Fatal(e)
			}
			if e := args.ApplyDefault("--team-id", r.Team); e != nil {
				t.Fatal(e)
			}
			if args.Workspace != tc.wantWorkspace || args.Value("--team-id") != tc.wantTeam {
				t.Fatalf("workspace %q, team %q", args.Workspace, args.Value("--team-id"))
			}
		})
	}
}

func TestRepositoryAccessDeniedAfterLinkDoesNotSwitchTeams(t *testing.T) {
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	root, err := currentRepositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store := cliconfig.Store{Dir: dir}
	r, err := cliconfig.Resolve(cliconfig.Default(), "staging", true, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if err = store.SetRepository(t.Context(), root, r, "ws", "team", "project"); err != nil {
		t.Fatal(err)
	}
	h := newContextHarness(t, nil)
	h.io.configDir = func() (string, error) { return dir, nil }
	calls := 0
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { calls++; return nil, userapi.ErrPermission }
	if e := runConfig(h.io, []string{"target", "--verify", "--profile", "staging", "--json"}); e == nil || calls != 1 || !strings.Contains(h.stdout.String()+h.stderr.String(), "PERMISSION_DENIED") {
		t.Fatalf("expected permission denied without retry, calls=%d: %v", calls, e)
	}
	if e := runConfig(h.io, []string{"link", "--workspace", "new-workspace", "--team-id", "new-team", "--profile", "staging", "--json"}); e == nil || calls != 2 {
		t.Fatalf("expected rejected replacement, calls=%d: %v", calls, e)
	}
	saved, err := store.Repository(root, r)
	if err != nil || saved.Team != "team" || saved.Project != "project" {
		t.Fatalf("rejected access replaced target: %+v %v", saved, err)
	}
}
