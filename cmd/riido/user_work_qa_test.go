package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestWorkCompletionMismatchPreservesSource(t *testing.T) {
	for _, tc := range []struct {
		status     string
		done, warn bool
	}{{"completed", false, true}, {"completed", true, false}, {"started", true, true}, {"started", false, false}, {"", false, false}} {
		w := userapi.Work{ComponentType: "task", IsDone: tc.done}
		if tc.status != "" {
			w.Status = &userapi.WorkStatus{StatusType: tc.status}
		}
		env := workReadEnvelope("req", w, w)
		if (len(env.Warnings) > 0) != tc.warn || env.Data.(map[string]any)["work"].(userapi.Work).IsDone != tc.done {
			t.Fatal(tc)
		}
	}
}

func TestDeletionErrorGivesFreshPreview(t *testing.T) {
	for _, err := range []error{userapi.ErrConflict, userapi.ErrNotFound} {
		e := deletionError(contextcli.Args{}, err)
		if !strings.Contains(e.NextAction, "delete-preview") {
			t.Fatal(e)
		}
	}
	for _, noInput := range []bool{true, false} {
		e := userAuthErrorFor(contextcli.Args{Options: contextcli.Options{NoInput: noInput}}, userauth.ErrStoreLocked)
		if strings.Contains(e.NextAction, "--no-input") != noInput {
			t.Fatal(e.NextAction)
		}
	}
}

func TestWorkBatchDuplicateWithoutLogin(t *testing.T) {
	h := newContextHarness(t, nil)
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { t.Fatal("opened credentials"); return nil, nil }
	err := h.io.runWorkBatch([]string{"done", "--targets", "RIID-1,RIID-1,RIID-2", "--team-id", "team-one", "--workspace", "workspace-one", "--idempotency-key", "batch-key-qa", "--dry-run", "--json"})
	var env struct{ Data standalonecli.WorkBatchResult }
	if err == nil || json.Unmarshal(h.stdout.Bytes(), &env) != nil || len(env.Data.Items) != 3 || env.Data.Items[1].Code != "DUPLICATE_TARGET" || env.Data.Items[2].Status != "not_attempted" || env.Data.Confirmation != "" {
		t.Fatal(h.stdout.String())
	}
}

func TestWorkConflictHintsAreCommandSpecific(t *testing.T) {
	args := contextcli.Args{}
	for _, code := range []string{"SESSION_CONFLICT", "WORK_CHANGE_CONFLICT"} {
		conflict := agentExecutionError(args, &userauth.Error{Code: code})
		if conflict.Code != contextcli.CodeConflict || !strings.Contains(conflict.NextAction, "새 키") {
			t.Fatal(conflict)
		}
	}
	if !strings.Contains(workReadError(args, userapi.ErrPermission).NextAction, "--locator-version") || strings.Contains(userAuthErrorFor(args, userapi.ErrPermission).NextAction, "--locator-version") {
		t.Fatal("locator hint outside work reads")
	}
}
