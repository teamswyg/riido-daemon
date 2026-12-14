package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func TestTerminalDecisionInput(t *testing.T) {
	for _, tc := range []struct {
		bulk    bool
		input   string
		approve bool
	}{
		{true, "삭제\n", true}, {true, "삭제 \n\n", false}, {true, "y\n\n", false}, {true, "삭제", false}, {false, "Y\r\n", true}, {false, "y\n", true}, {false, "yes\n\n", false}, {false, "\n", false}, {false, "N\n", false}, {false, "\x1b\n", false}, {false, "y", false}, {true, "x\n삭제\n", true},
	} {
		var w bytes.Buffer
		err := askDecision(t.Context(), strings.NewReader(tc.input), &w, cliui.Plain, "확인", tc.bulk)
		if (err == nil) != tc.approve || err != nil && !errors.Is(err, standalonecli.ErrDecisionCancelled) || strings.Contains(w.String(), "\x1b") || !strings.HasPrefix(w.String(), "? ") {
			t.Errorf("%q, bulk %v, err %v", tc.input, tc.bulk, err)
		}
	}
}

func TestTerminalDeletionPreviewPinned(t *testing.T) {
	root := userapi.DeletionItem{ID: "a", InTrash: true}
	first := &userapi.DeletionPreview{TargetID: "a", Version: "version", Total: 2, Items: []userapi.DeletionItem{root}}
	for _, kind := range []string{"ok", "duplicate", "wrongVersion", "wrongTotal", "outside", "missing", "noRoot"} {
		items, err := deletionList(first, func(p userapi.ActivityPagination) (*userapi.DeletionPreview, error) {
			next := *first
			next.Items = []userapi.DeletionItem{root, {ID: "b", InTrash: true}}
			switch kind {
			case "duplicate":
				next.Items[1] = root
			case "wrongVersion":
				next.Version = "changed"
			case "wrongTotal":
				next.Total++
			case "outside":
				next.Items[1].InTrash = false
			case "missing":
				next.Items = nil
			case "noRoot":
				next.Items[0].ID = "c"
			}
			return &next, nil
		})
		if (err == nil) != (kind == "ok") || err == nil && len(items) != 2 {
			t.Error(kind, err)
		}
	}
}

func TestPlainDecisionOutput(t *testing.T) {
	t.Setenv("TERM", "dumb")
	t.Setenv("RIIDO_CLI_PLAIN", "1")
	for _, tc := range []struct {
		err  error
		want string
	}{
		{standalonecli.ErrDecisionCancelled, "요청을 취소했습니다."},
		{standalonecli.ErrDecisionUnknown, "처리 결과를 확인하지 못했습니다."},
		{standalonecli.ErrDecisionFailed, "확인을 완료하지 못해 요청을 중단했습니다."},
	} {
		var out bytes.Buffer
		c := contextIO{stderr: &out}
		err := c.decisionError(tc.err)
		var reported reportedExit
		if !errors.Is(err, tc.err) || !errors.As(err, &reported) || reported.ExitCode() != 1 || strings.Count(out.String(), tc.want) != 1 || strings.Contains(out.String(), "\x1b") {
			t.Errorf("decision result %v, output %q", err, out.String())
		}
	}
}

func TestPlainDeletionPreviewBeforePrompt(t *testing.T) {
	t.Setenv("TERM", "dumb")
	var out bytes.Buffer
	c := contextIO{stderr: &out}
	if err := c.decisionLine("info", "첨부 파일 sample.txt"); err != nil {
		t.Fatal(err)
	}
	if err := c.decisionLine("destructive", "영구 삭제하면 복구할 수 없습니다."); err != nil {
		t.Fatal(err)
	}
	err := askDecision(t.Context(), strings.NewReader("\n"), &out, cliui.Plain, "삭제할까요? (y/N)", false)
	if !errors.Is(err, standalonecli.ErrDecisionCancelled) || out.String() != "i 첨부 파일 sample.txt\n! 영구 삭제하면 복구할 수 없습니다.\n? 삭제할까요? (y/N) " {
		t.Fatalf("%q: %v", out.String(), err)
	}
	if err := (contextIO{}).decisionLine("destructive", "경고"); err == nil {
		t.Fatal("missing output stream must stop approval")
	}
}
