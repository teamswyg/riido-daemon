package main

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

func TestCapabilityNotesDescribeWhatPeopleCanUse(t *testing.T) {
	internal := regexp.MustCompile(`exit \d|배포(가|이)? ?필요|활성화 필요|authorizer|monolith|control-plane|read-scope|explicit-read|getCLI|라벨`)
	for _, command := range contextcli.Capabilities("test").Commands {
		if found := internal.FindString(command.Note); found != "" {
			t.Errorf("%s: %q in %q", command.Name, found, command.Note)
		}
		if command.Name == "auth login" && strings.Contains(command.Note, "--desktop/--with-token") {
			t.Error("--desktop is supported by auth login")
		}
		if command.Name == "work get" && !strings.Contains(command.Note, "작업 키") {
			t.Error("work get accepts a work key")
		}
	}
	var help bytes.Buffer
	if err := runHelp(&help, []string{"--all"}); err != nil {
		t.Fatal(err)
	}
	if out := help.String(); strings.Contains(out, "라벨") || strings.Contains(out, "(exit 8)") {
		t.Error("help still uses internal wording")
	}
}

func TestWorkCreatePreviewKeepsLineBreaks(t *testing.T) {
	args := []string{"create", "--title", "제목", "--description", "첫 줄\n- 목록\x1b[31m", "--workspace", "ws", "--team-id", "team", "--dry-run"}
	h := newContextHarness(t, nil)
	if err := runWork(h.io, args); err != nil {
		t.Fatal(err)
	}
	out := h.stdout.String()
	if strings.Contains(out, `\n`) || strings.Contains(out, "\x1b[31m") || !strings.Contains(out, "본문\n  첫 줄\n  - 목록") || !strings.Contains(out, "\n  \"title\": \"제목\"\n") {
		t.Fatalf("%q", out)
	}
	h = newContextHarness(t, nil)
	if err := runWork(h.io, append(args, "--json")); err != nil {
		t.Fatal(err)
	}
	var env struct {
		Data struct {
			Changes struct{ Description string }
		}
	}
	if err := json.Unmarshal(h.stdout.Bytes(), &env); err != nil || env.Data.Changes.Description != "첫 줄\n- 목록\x1b[31m" {
		t.Fatal(err, h.stdout.String())
	}
}
