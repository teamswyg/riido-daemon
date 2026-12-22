package main

import (
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

func TestSessionApprovalInput(t *testing.T) {
	for _, tc := range []struct {
		action string
		flags  []string
		silent bool
	}{
		{"heartbeat", nil, true},
		{"heartbeat", []string{"--once"}, false},
		{"heartbeat", []string{"--once", "--no-input"}, true},
		{"heartbeat", []string{"--once", "--json"}, true},
		{"heartbeat", []string{"--once", "--dry-run"}, true},
		{"link", nil, false},
		{"release", []string{"--no-input"}, true},
		{"push", []string{"--once", "--json"}, true},
	} {
		args, err := contextcli.ParseArgs(tc.flags, contextcli.ArgSpec{Bools: []string{"--once", "--dry-run"}})
		if err != nil {
			t.Fatal(err)
		}
		if sessionRequiresNoInput(args, tc.action) != tc.silent {
			t.Errorf("unexpected prompt policy for %s %v", tc.action, tc.flags)
		}
	}
}
