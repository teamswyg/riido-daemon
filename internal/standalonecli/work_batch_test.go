package standalonecli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestWorkBatchChecksPlanAndResumesAfterPartialFailure(t *testing.T) {
	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"cliGrantId":"parent-login"}`))
	read := userauth.Credential{TokenType: "Bearer", SessionID: "read", AccessToken: "fixture." + claims + ".fixture", RefreshToken: "refresh-read", ExpiresAt: time.Now().Add(time.Hour)}
	write := userauth.Credential{TokenType: "Bearer", SessionID: "write", AccessToken: "write", RefreshToken: "refresh-write", Scope: userauth.WorkManageScope, ExpiresAt: read.ExpiresAt}
	store := &taskChangeStore{testStore: &testStore{present: true, credential: read}, write: &testStore{present: true, credential: write}, scope: write.Scope}
	receipts := map[string]string{}
	attempts := map[string]int{}
	version := "2026-12-01T00:00:00Z"
	var wrongReplyKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			Query     string
			Variables struct {
				Reference, Key string
				Input          userauth.WorkChange
			}
		}
		if json.NewDecoder(r.Body).Decode(&v) != nil {
			t.Error("bad request")
			return
		}
		switch {
		case strings.Contains(v.Query, "getMyAccountInfo"):
			fmt.Fprint(w, `{"data":{"getMyAccountInfo":{"id":"user-one"}}}`)
		case strings.Contains(v.Query, "resolveCLIWorkReference"):
			id := v.Variables.Reference
			number := 22
			if id == "task-two" {
				number = 23
			}
			fmt.Fprintf(w, `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","teamId":"team-one","id":%q,"key":"RD-%d","keyNumber":"%d","componentType":"task","updatedAt":%q}}}`, id, number, number, version)
		case strings.Contains(v.Query, "getCLIWorkReceipt"):
			if saved := receipts[v.Variables.Key]; saved != "" {
				fmt.Fprintf(w, `{"data":{"getCLIWorkReceipt":%q}}`, saved)
			} else {
				fmt.Fprint(w, `{"data":{"getCLIWorkReceipt":null}}`)
			}
		case strings.Contains(v.Query, "applyCLIWorkChange"):
			change := v.Variables.Input
			if change.ExpectedUpdatedAt != version || change.ExpectedUserID != "user-one" || change.Action != "ARCHIVE" || r.Header.Get("Authorization") != "Bearer write" {
				t.Error("write not pinned to preview")
			}
			attempts[change.ComponentID]++
			if change.ComponentID == "task-two" && attempts["task-two"] == 1 {
				fmt.Fprint(w, `{"errors":[{"extensions":{"code":"conflict"}}]}`)
				return
			}
			receipts[change.Key] = change.ComponentID
			if change.Key == wrongReplyKey {
				fmt.Fprint(w, `{"data":{"applyCLIWorkChange":"unrelated-task"}}`)
				return
			}
			fmt.Fprintf(w, `{"data":{"applyCLIWorkChange":%q}}`, change.ComponentID)
		default:
			t.Error("unexpected operation")
		}
	}))
	defer server.Close()
	svc, err := New(Config{APIOrigin: server.URL, Store: store, HTTPClient: server.Client(), OpenBrowser: func(context.Context, string) error { return fmt.Errorf("unexpected consent") }})
	if err != nil {
		t.Fatal(err)
	}
	q := WorkBatchRequest{WorkspaceID: "workspace-one", TeamID: "team-one", Action: "ARCHIVE", Targets: []string{"task-one", "task-two"}, Key: "archive-example"}
	preview, err := svc.WorkBatch(t.Context(), q, "")
	if err != nil || len(preview.Confirmation) != 64 || len(attempts) != 0 {
		t.Fatal("preview", err)
	}
	version = "2026-12-02T00:00:00Z"
	if _, err = svc.WorkBatch(t.Context(), q, preview.Confirmation); !errors.Is(err, userapi.ErrConflict) || len(attempts) != 0 {
		t.Fatal("stale confirmation", err)
	}
	preview, err = svc.WorkBatch(t.Context(), q, "")
	if err != nil {
		t.Fatal(err)
	}
	partial, err := svc.WorkBatch(t.Context(), q, preview.Confirmation)
	if !errors.Is(err, ErrBatchIncomplete) || partial.Items[0].Status != "saved" || partial.Items[1].Code != "WORK_CHANGE_CONFLICT" {
		t.Fatal(partial, err)
	}
	retry, err := svc.WorkBatch(t.Context(), q, "")
	if err != nil || retry.Items[0].Status != "already_saved" || retry.Items[1].Status != "pending" {
		t.Fatal(retry, err)
	}
	done, err := svc.WorkBatch(t.Context(), q, retry.Confirmation)
	if err != nil || done.Items[1].Status != "saved" || attempts["task-one"] != 1 || attempts["task-two"] != 2 {
		t.Fatal(done, attempts, err)
	}

	// The first item was committed, but its response named a different task.
	// Stop before the next item, then resume using the actual receipt.
	q.Key = "archive-second-batch"
	plan, err := svc.WorkBatch(t.Context(), q, "")
	if err != nil {
		t.Fatal(err)
	}
	wrongReplyKey = plan.Items[0].RequestKey
	interrupted, err := svc.WorkBatch(t.Context(), q, plan.Confirmation)
	if !errors.Is(err, ErrBatchIncomplete) || interrupted.Items[0].Status != "unconfirmed" || interrupted.Items[0].ID != "task-one" ||
		interrupted.Items[1].Status != "pending" || attempts["task-one"] != 2 || attempts["task-two"] != 2 {
		t.Fatal(interrupted, attempts, err)
	}
	resume, err := svc.WorkBatch(t.Context(), q, "")
	if err != nil || resume.Items[0].Status != "already_saved" || resume.Items[1].Status != "pending" {
		t.Fatal(resume, err)
	}
	finished, err := svc.WorkBatch(t.Context(), q, resume.Confirmation)
	if err != nil || finished.Items[1].Status != "saved" || attempts["task-one"] != 2 || attempts["task-two"] != 3 {
		t.Fatal(finished, attempts, err)
	}
}
