package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type deadlineProbeStore struct {
	cliMemoryStore
	deadline time.Time
}

func (s *deadlineProbeStore) Lock(ctx context.Context) (func(), error) {
	s.deadline, _ = ctx.Deadline()
	return nil, userauth.ErrNotAuthenticated
}

func TestPersonalCommandApprovalDeadlines(t *testing.T) {
	const confirm = " --confirm --idempotency-key demo"
	const stamp = "2026-12-12T00:00:00Z"
	const revision = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	project := func(c contextIO, args []string) error { return runProjectManagement(c, "project", args) }
	for _, tc := range []struct {
		name, args, envTimeout string
		run                    func(contextIO, []string) error
		want                   time.Duration
	}{
		{"meeting edit", "edit meeting-a --title renamed --expected-updated-at " + stamp + confirm, "", runMeeting, 5 * time.Minute},
		{"meeting link", "link-add meeting-a --url https://example.org" + confirm, "", runMeeting, 5 * time.Minute},
		{"meeting schedule", "from-template template-a --start 2027-02-10 --expected-updated-at " + stamp + confirm, "", runMeeting, 5 * time.Minute},
		{"meeting trash", "delete meeting-a --expected-updated-at " + stamp + confirm, "", runMeeting, 5 * time.Minute},
		{"document edit", "edit doc-a --kind backlog --description text --expected-revision " + revision + confirm, "", runDocument, 5 * time.Minute},
		{"project edit", "edit project-a --title renamed --expected-updated-at " + stamp + confirm, "", project, 5 * time.Minute},
		{"mark read", "read notification-a", "", runInbox, 5 * time.Minute},
		{"subscribe", "subscribe work-a", "", runInbox, 5 * time.Minute},
		{"subscription query", "subscription work-a", "", runInbox, 30 * time.Second},
		{"trash preview", "delete meeting-a --dry-run", "", runMeeting, 30 * time.Second},
		{"explicit time", "subscribe work-a --timeout 12s", "18s", runInbox, 12 * time.Second},
		{"environment time", "subscribe work-a", "18s", runInbox, 18 * time.Second},
		{"saved time", "subscribe work-a", "", runInbox, 24 * time.Second},
		{"unattended", "subscribe work-a --no-input", "", runInbox, 30 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &deadlineProbeStore{}
			h := newContextHarness(t, map[string]string{"RIIDO_CLI_TIMEOUT": tc.envTimeout, "RIIDO_CLI_WORKSPACE": "workspace-a", "RIIDO_CLI_TEAM": "team-a"})
			svc, err := standalonecli.New(standalonecli.Config{APIOrigin: "http://127.0.0.1:1", Store: store})
			if err != nil {
				t.Fatal(err)
			}
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
			if tc.name == "saved time" {
				dir := t.TempDir()
				h.io.configDir = func() (string, error) { return dir, nil }
				if err := runConfig(h.io, []string{"set", "timeout", "24s"}); err != nil {
					t.Fatal(err)
				}
			}
			args := append(strings.Fields(tc.args), "--json")
			start := time.Now()
			err = tc.run(h.io, args)
			if err == nil || store.deadline.IsZero() {
				t.Fatalf("did not reach credential store: %v %s", err, h.stdout.String())
			}
			if store.deadline.Before(start.Add(tc.want)) || store.deadline.After(time.Now().Add(tc.want)) {
				t.Errorf("command deadline in %v, want %v", store.deadline.Sub(start).Round(time.Second), tc.want)
			}
		})
	}
}
