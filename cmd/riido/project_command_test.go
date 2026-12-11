package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestProjectCreationPreviewAndSelection(t *testing.T) {
	for _, tc := range []struct {
		kind, extra string
		ok          bool
	}{
		{"project", "", true},
		{"milestone", "--project-id project-b", true},
		{"milestone", "", true},
		{"project", "--project-id project-b", false},
		{"milestone", "--project-id a/b", false},
		{"project", "--confirm", false},
		{"project", "--dry-run --confirm --idempotency-key create-1", false},
	} {
		t.Run(tc.kind+" "+tc.extra, func(t *testing.T) {
			h := newContextHarness(t, nil)
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
				t.Fatal("preview opened a session")
				return nil, nil
			}
			args := append([]string{"create", "--workspace", "workspace", "--title", "같은 이름", "--json"}, strings.Fields(tc.extra)...)
			err := runProjectManagement(h.io, tc.kind, args)
			if !tc.ok {
				if err == nil {
					t.Fatal("expected invalid arguments")
				}
				return
			}
			if err != nil || !json.Valid(h.stdout.Bytes()) || !strings.Contains(h.stdout.String(), "같은 이름") || !strings.Contains(h.stdout.String(), tc.kind) {
				t.Fatal(err, h.stdout.String(), h.stderr.String())
			}
			if strings.Contains(tc.extra, "project-b") && !strings.Contains(h.stdout.String(), "project-b") {
				t.Fatal("parent selection missing from preview")
			}
		})
	}
}
