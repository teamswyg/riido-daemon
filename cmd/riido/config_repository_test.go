package main

import (
	"testing"

	"github.com/teamswyg/riido-daemon/internal/cliconfig"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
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
