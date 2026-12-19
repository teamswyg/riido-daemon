package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestWorkDescriptionPreviewUsesExactInput(t *testing.T) {
	content := "# 회의\r\n\n  첫째\n둘째\n"
	path := filepath.Join(t.TempDir(), "긴 본문.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, command := range [][]string{{"create", "--title", "검토"}, {"update", "RD-22", "--expected-revision", strings.Repeat("a", 64)}} {
		for _, tc := range []struct {
			flags []string
			stdin string
			want  string
		}{
			{[]string{"--description-file", path}, "", content},
			{[]string{"--description-file", "-"}, content, content},
			{[]string{"--description-file=-"}, "", ""},
			{[]string{"--description", content}, "", content},
		} {
			h := newContextHarness(t, nil)
			h.io.stdin = strings.NewReader(tc.stdin)
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
				t.Fatal("preview opened a user session")
				return nil, nil
			}
			args := append(slices.Clone(command), "--workspace", "ws", "--team-id", "team", "--dry-run", "--json")
			if err := runWork(h.io, append(args, tc.flags...)); err != nil {
				t.Fatal(err)
			}
			var result struct{ Data workChangePreview }
			if err := json.Unmarshal(h.stdout.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if d := result.Data.Changes.Description; !result.Data.DryRun || d == nil || *d != tc.want {
				t.Fatalf("%s %v preview changed or omitted the body", command[0], tc.flags)
			}
		}
	}
}

func TestWorkDescriptionFailureBeforeWrite(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("--dry-run", []byte("text"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		flags []string
		input io.Reader
	}{
		{"missing file", []string{"--description-file", filepath.Join(t.TempDir(), "missing")}, nil},
		{"missing path before flag", []string{"--description-file", "--dry-run"}, nil},
		{"directory", []string{"--description-file", t.TempDir()}, nil},
		{"mixed sources", []string{"--description", "", "--description-file=-"}, nil},
		{"repeated file", []string{"--description-file=-", "--description-file=-"}, nil},
		{"repeated inline", []string{"--description=a", "--description=b"}, nil},
		{"prompt with no input", []string{"--description-file=-", "--prompt", "--no-input"}, nil},
		{"prompt without pipe", []string{"--description", "text", "--prompt"}, nil},
		{"read error", []string{"--description-file=-"}, iotest.ErrReader(errors.New("unreadable"))},
		{"too large", []string{"--description-file=-"}, strings.NewReader(strings.Repeat("a", maxWorkDescriptionBytes+1))},
		{"invalid text", []string{"--description-file=-"}, strings.NewReader("\xff")},
		{"nul", []string{"--description-file=-"}, strings.NewReader("x\x00y")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newContextHarness(t, nil)
			h.io.stdin = tc.input
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
				t.Fatal("invalid input opened a write session")
				return nil, nil
			}
			args := []string{"update", "RD-22", "--workspace", "ws", "--team-id", "team", "--json"}
			if err := runWork(h.io, append(args, tc.flags...)); err == nil {
				t.Fatal("invalid input accepted")
			}
		})
	}
}

func TestWorkDescriptionFileBoundaries(t *testing.T) {
	p := filepath.Join(t.TempDir(), "body.md")
	for _, n := range []int{0, maxWorkDescriptionBytes, maxWorkDescriptionBytes + 1} {
		body := strings.Repeat("x", n)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := readWorkDescription(p, nil)
		if n > maxWorkDescriptionBytes {
			if err == nil {
				t.Fatal("oversize file accepted")
			}
		} else if err != nil || got != body {
			t.Fatalf("file of %d bytes did not round trip: %v", n, err)
		}
	}
}

func TestWorkDescriptionPromptNeedsForegroundTerminal(t *testing.T) {
	args, err := contextcli.ParseArgs([]string{"--description-file=-", "--prompt"}, contextcli.ArgSpec{Values: []string{"--description-file"}, Bools: []string{"--prompt"}})
	if err != nil {
		t.Fatal(err)
	}
	readEnd, writeEnd, pipeErr := os.Pipe()
	if pipeErr != nil {
		t.Fatal(pipeErr)
	}
	defer readEnd.Close()
	defer writeEnd.Close()
	if canPromptForUserSession(args, readEnd, writeEnd) {
		t.Fatal("background pipeline can prompt")
	}
}
