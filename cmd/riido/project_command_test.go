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
		{"milestone", "", false},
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

func TestProjectEditPreview(t *testing.T) {
	const version = "2026-12-12T06:05:04.123456Z"
	for _, tc := range []struct {
		kind, flags string
		valid       bool
	}{
		{"project", "--title renamed --start-date 2026-12-13 --end-date 2026-12-14 --timezone Asia/Seoul", true},
		{"milestone", "--clear-end-date", true},
		{"project", "--clear-start-date", true},
		{"project", "--start-date 2026-12-18 --end-date 2026-12-14", false},
		{"project", "--end-date 2026-12-14 --clear-end-date", false},
		{"milestone", "--start-date 2026-12-13", false},
		{"milestone", "--clear-start-date", false},
		{"milestone", "--project-id unrelated", false},
		{"project", "--title a --title b", false},
		{"project", "--description 새본문 --expected-body-revision " + strings.Repeat("a", 64), true},
		{"milestone", "--description 새본문 --expected-body-revision " + strings.Repeat("f", 64), true},
		{"project", "--description 새본문", false},
		{"project", "--expected-body-revision " + strings.Repeat("a", 64), false},
		{"project", "--description 새본문 --expected-body-revision invalid", false},
		{"milestone", "--description 새본문 --description-file missing", false},
		{"project", "--title changed --confirm", false},
		{"project", "", false},
	} {
		t.Run(tc.kind+" "+tc.flags, func(t *testing.T) {
			h := newContextHarness(t, nil)
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
				t.Fatal("preview or invalid input opened a session")
				return nil, nil
			}
			args := append([]string{"edit", "-12345678901234567890", "--workspace", "ws", "--expected-updated-at", version, "--json"}, strings.Fields(tc.flags)...)
			err := runProjectManagement(h.io, tc.kind, args)
			if !tc.valid {
				if err == nil {
					t.Fatal("expected input error")
				}
				return
			}
			if err != nil {
				t.Fatal(err, h.stderr.String())
			}
			out := h.stdout.String()
			for _, want := range []string{"UPDATE", "-12345678901234567890", version} {
				if !strings.Contains(out, want) {
					t.Fatalf("missing %s in preview %s", want, out)
				}
			}
			if strings.Contains(tc.flags, "Asia/Seoul") && (!strings.Contains(out, "2026-12-12T15:00:00.000Z") || !strings.Contains(out, "2026-12-13T15:00:00.000Z")) {
				t.Fatal(out)
			}
		})
	}
}

func TestProjectArchiveRestorePreview(t *testing.T) {
	for _, kind := range []string{"project", "milestone"} {
		for _, sub := range []string{"archive", "restore"} {
			t.Run(kind+" "+sub, func(t *testing.T) {
				h := newContextHarness(t, nil)
				h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
					t.Fatal("preview or invalid input opened a session")
					return nil, nil
				}
				args := []string{sub, "target-id", "--expected-updated-at", "2026-12-12T06:05:04Z", "--workspace", "ws", "--json"}
				if err := runProjectManagement(h.io, kind, args); err != nil {
					t.Fatal(err, h.stdout.String())
				}
				var preview struct {
					Data struct {
						Change    struct{ Action, ComponentID, ExpectedUpdatedAt string }
						Completed bool
						Impact    string
					}
				}
				if err := json.Unmarshal(h.stdout.Bytes(), &preview); err != nil || preview.Data.Completed || preview.Data.Change.Action != strings.ToUpper(sub) || preview.Data.Change.ComponentID != "target-id" || preview.Data.Change.ExpectedUpdatedAt == "" || preview.Data.Impact == "" {
					t.Fatal(err, h.stdout.String())
				}
				for _, extra := range [][]string{{"--title", "이름"}, {"--clear-start-date"}, {"--confirm"}, {"--dry-run", "--confirm", "--idempotency-key", "archive-1"}} {
					if err := runProjectManagement(h.io, kind, append(append([]string(nil), args...), extra...)); err == nil {
						t.Fatal("accepted incompatible arguments", extra)
					}
				}
			})
		}
	}
}
