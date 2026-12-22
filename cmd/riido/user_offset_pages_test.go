package main

import (
	"errors"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestUserWideOffsetArguments(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(contextIO, []string) error
		args []string
	}{
		{"comments", runWork, []string{"comments", "work-one"}},
		{"intake", runIntake, []string{"list", "--created-at-start", "2026-12-20T21:00:00+09:00", "--created-at-end", "2026-12-20T13:00:00Z"}},
		{"backlog", runBacklog, []string{"list", "--section-id", "section-one"}},
		{"sections", runBacklog, []string{"sections", "--query", "a"}},
		{"flat", runBacklog, []string{"sections", "--flat", "true"}},
		{"sprint", runSprint, []string{"list"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, v := range []struct {
				page, limit string
				valid       bool
			}{{"2", "101", true}, {"3", "205", true}, {"2", "2147483647", false}, {"1", "2147483648", false}} {
				h := newContextHarness(t, nil)
				opened := false
				h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
					opened = true
					return nil, errors.New("fixture session")
				}
				args := append(append([]string(nil), tc.args...), "--team-id", "team-one", "--page", v.page, "--limit", v.limit, "--json")
				if err := tc.run(h.io, args); err == nil || opened != v.valid {
					t.Errorf("%v opened=%t, err=%v", args, opened, err)
				}
			}
		})
	}
}
