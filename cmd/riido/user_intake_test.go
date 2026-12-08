package main

import (
	"errors"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestIntakeDispatchValidatesBeforeCredentialAccess(t *testing.T) {
	for _, tc := range []struct {
		name                string
		args                []string
		agent, opensSession bool
	}{
		{"open", []string{"list", "--team-id", "team-one"}, false, true},
		{"closed page", []string{"list", "--team-id", "team-one", "--closed", "--page", "2", "--limit", "1"}, false, true},
		{"detail", []string{"get", "req-1", "--team-id", "team-one"}, false, true},
		{"detail with body", []string{"get", "req-1", "--team-id", "team-one", "--body"}, false, true},
		{"missing team", []string{"list"}, false, false},
		{"missing id", []string{"get", "--team-id", "team-one"}, false, false},
		{"limit on detail", []string{"get", "req-1", "--team-id", "team-one", "--limit", "10"}, false, false},
		{"extra filter", []string{"get", "req-1", "--team-id", "team-one", "--closed"}, false, false},
		{"end of page overflows", []string{"list", "--team-id", "team-one", "--page", "21474837", "--limit", "100"}, false, false},
		{"agent", []string{"get", "req-1", "--team-id", "team-one"}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var env map[string]string
			if tc.agent {
				env = agentVars()
			}
			h := newContextHarness(t, env)
			opened := false
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
				opened = true
				return nil, errors.New("test session")
			}
			if err := runIntake(h.io, tc.args); err == nil || opened != tc.opensSession {
				t.Fatalf("session opened=%v, err=%v", opened, err)
			}
		})
	}
}
