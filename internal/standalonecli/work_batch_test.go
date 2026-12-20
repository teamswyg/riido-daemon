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

type workBatchFixture struct {
	version   string
	receipts  map[string]string
	attempts  map[string]int
	refreshes int
}

func newWorkBatchFixture(t *testing.T, reply func(*workBatchFixture, http.ResponseWriter, userauth.WorkChange) bool) (*Service, *workBatchFixture) {
	t.Helper()
	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"cliGrantId":"parent-login"}`))
	read := userauth.Credential{TokenType: "Bearer", SessionID: "read", AccessToken: "fixture." + claims + ".fixture", RefreshToken: "refresh-read", ExpiresAt: time.Now().Add(time.Hour)}
	write := userauth.Credential{TokenType: "Bearer", SessionID: "write", AccessToken: "write", RefreshToken: "refresh-write", Scope: userauth.WorkManageScope, ExpiresAt: read.ExpiresAt}
	store := &taskChangeStore{testStore: &testStore{present: true, credential: read}, write: &testStore{present: true, credential: write}, scope: write.Scope}
	f := &workBatchFixture{version: "2026-12-01T00:00:00Z", receipts: map[string]string{}, attempts: map[string]int{}}
	writeToken := "write"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			f.refreshes++
			writeToken = "renewed"
			fmt.Fprint(w, `{"access_token":"renewed","refresh_token":"next","token_type":"Bearer","expires_in":600,"refresh_recovery":"v1"}`)
			return
		}
		var v struct {
			Query     string
			Variables struct {
				Kind, Reference, Key, ComponentID string
				Input                             userauth.WorkChange
			}
		}
		if json.NewDecoder(r.Body).Decode(&v) != nil {
			t.Error("bad request")
			return
		}
		switch {
		case strings.Contains(v.Query, "getCLIWorkOptions"):
			fmt.Fprintf(w, `{"data":{"getCLIWorkOptions":{"workspaceId":"workspace-one","teamId":"team-one","kind":%q,"page":1,"items":[{"id":"mem","name":"Same"},{"id":"mem2","name":"Same"},{"id":"label-id","name":"qa"}]}}}`, v.Variables.Kind)
		case strings.Contains(v.Query, "getMyAccountInfo"):
			fmt.Fprint(w, `{"data":{"getMyAccountInfo":{"id":"user-one"}}}`)
		case strings.Contains(v.Query, "resolveCLIWorkReference"):
			id := v.Variables.Reference
			number := map[string]int{"task-one": 22, "task-two": 23, "task-three": 24}[id]
			fmt.Fprintf(w, `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","teamId":"team-one","id":%q,"key":"RD-%d","keyNumber":"%d","componentType":"task","updatedAt":%q}}}`, id, number, number, f.version)
		case strings.Contains(v.Query, "getComponent("):
			fmt.Fprintf(w, `{"data":{"getComponent":{"id":%q,"workspaceId":"workspace-one","ownerTeamId":"team-one","componentType":"task","schemaVersion":"riido-work-detail.v2","canEdit":true,"componentMembers":[],"componentLabels":[],"updatedAt":%q,"status":{"statusType":"inProgress"}}}}`, v.Variables.ComponentID, f.version)
		case strings.Contains(v.Query, "getCLIWorkReceipt"):
			if saved := f.receipts[v.Variables.Key]; saved != "" {
				fmt.Fprintf(w, `{"data":{"getCLIWorkReceipt":%q}}`, saved)
			} else {
				fmt.Fprint(w, `{"data":{"getCLIWorkReceipt":null}}`)
			}
		case strings.Contains(v.Query, "applyCLIWorkChange"):
			change := v.Variables.Input
			if change.ExpectedUpdatedAt != f.version || change.ExpectedUserID != "user-one" || (change.Action != "ARCHIVE" && change.Action != "UPDATE") || r.Header.Get("Authorization") != "Bearer "+writeToken {
				t.Error("write not pinned to preview")
			}
			f.attempts[change.ComponentID]++
			if reply(f, w, change) {
				return
			}
			f.receipts[change.Key] = change.ComponentID
			fmt.Fprintf(w, `{"data":{"applyCLIWorkChange":%q}}`, change.ComponentID)
		default:
			t.Error("unexpected operation")
		}
	}))
	t.Cleanup(server.Close)
	svc, err := New(Config{APIOrigin: server.URL, Store: store, HTTPClient: server.Client(), OpenBrowser: func(context.Context, string) error { return fmt.Errorf("unexpected consent") }})
	if err != nil {
		t.Fatal(err)
	}
	return svc, f
}

func TestWorkBatchChecksPlanAndResumesAfterPartialFailure(t *testing.T) {
	var wrongReplyKey string
	svc, f := newWorkBatchFixture(t, func(f *workBatchFixture, w http.ResponseWriter, change userauth.WorkChange) bool {
		if change.ComponentID == "task-two" && f.attempts["task-two"] == 1 {
			fmt.Fprint(w, `{"errors":[{"extensions":{"code":"conflict"}}]}`)
			return true
		}
		if change.Key == wrongReplyKey {
			f.receipts[change.Key] = change.ComponentID
			fmt.Fprint(w, `{"data":{"applyCLIWorkChange":"unrelated-task"}}`)
			return true
		}
		return false
	})
	attempts := f.attempts
	q := WorkBatchRequest{WorkspaceID: "workspace-one", TeamID: "team-one", Action: "ARCHIVE", Targets: []string{"task-one", "task-two"}, Key: "archive-example"}
	preview, err := svc.WorkBatch(t.Context(), q, "")
	if err != nil || len(preview.Confirmation) != 64 || len(attempts) != 0 {
		t.Fatal("preview", err)
	}
	f.version = "2026-12-02T00:00:00Z"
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
		interrupted.Items[1].Status != "not_attempted" || attempts["task-one"] != 2 || attempts["task-two"] != 2 {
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

func TestWorkBatchHandlesWriteRejection(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		expired bool
	}{
		{"HTTP 401", http.StatusUnauthorized, "", true},
		{"GraphQL authentication", http.StatusOK, `{"errors":[{"extensions":{"code":"authentication_required"}}]}`, true},
		{"GraphQL item and authentication errors", http.StatusOK, `{"errors":[{"extensions":{"code":"permission_denied"}},{"extensions":{"code":"authentication_required"}}]}`, true},
		{"HTTP 403", http.StatusForbidden, "", false},
		{"GraphQL permission", http.StatusOK, `{"errors":[{"extensions":{"code":"permission_denied"}}]}`, false},
		{"GraphQL missing item", http.StatusOK, `{"errors":[{"extensions":{"code":"not_found"}}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, f := newWorkBatchFixture(t, func(f *workBatchFixture, w http.ResponseWriter, change userauth.WorkChange) bool {
				if change.ComponentID != "task-two" || f.attempts[change.ComponentID] != 1 {
					return false
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
				return true
			})
			q := WorkBatchRequest{WorkspaceID: "workspace-one", TeamID: "team-one", Action: "ARCHIVE", Targets: []string{"task-one", "task-two", "task-three"}, Key: "archive-example"}
			preview := func() WorkBatchResult {
				t.Helper()
				plan, err := svc.WorkBatch(t.Context(), q, "")
				if err != nil || len(plan.Items) != len(q.Targets) {
					t.Fatalf("preview: %v, %v", plan, err)
				}
				return plan
			}
			partial, err := svc.WorkBatch(t.Context(), q, preview().Confirmation)
			if len(partial.Items) != 3 || partial.Items[0].Status != "saved" || f.refreshes != 0 {
				t.Fatalf("first pass: %+v, refreshes %d, error %v", partial.Items, f.refreshes, err)
			}
			wantRefreshes := 0
			wantCode := "WORK_CHANGE_DENIED"
			if strings.Contains(tc.body, "not_found") {
				wantCode = "WORK_CHANGE_NOT_FOUND"
			}
			if tc.expired {
				wantRefreshes = 1
				if !errors.Is(err, ErrWriteRefreshRequired) || partial.Items[1].Status != "failed" || partial.Items[2].Status != "not_attempted" || f.attempts["task-three"] != 0 {
					t.Fatalf("session expiry: %+v, attempts %v, error %v", partial.Items, f.attempts, err)
				}
			} else if !errors.Is(err, ErrBatchIncomplete) || partial.Items[1].Code != wantCode || partial.Items[2].Status != "saved" {
				t.Fatalf("item rejection: %+v, error %v", partial.Items, err)
			}
			next := preview()
			if next.Items[0].Status != "already_saved" || next.Items[1].Status != "pending" || f.refreshes != 0 {
				t.Fatalf("fresh preview: %+v, refreshes %d", next.Items, f.refreshes)
			}
			_, err = svc.WorkBatch(t.Context(), q, next.Confirmation)
			if err != nil || f.refreshes != wantRefreshes || len(f.receipts) != 3 || f.attempts["task-one"] != 1 || f.attempts["task-two"] != 2 || f.attempts["task-three"] != 1 {
				t.Fatalf("explicit retry: attempts %v, receipts %d, refreshes %d, error %v", f.attempts, len(f.receipts), f.refreshes, err)
			}
		})
	}
}

func TestWorkBatchIdentifiesInvalidReferenceWithoutApproval(t *testing.T) {
	svc, f := newWorkBatchFixture(t, nil)
	q := WorkBatchRequest{WorkspaceID: "workspace-one", TeamID: "team-one", Action: "ARCHIVE", Targets: []string{"task-one", "task-one", "task-three"}, Key: "dup"}
	result, err := svc.WorkBatch(t.Context(), q, "")
	if err == nil || result.Confirmation != "" || len(result.Items) != 3 || result.Items[1].Status != "failed" || result.Items[1].Code != "DUPLICATE_TARGET" || result.Items[2].Status != "not_attempted" || len(f.attempts) > 0 {
		t.Fatalf("preflight: %+v %v", result, err)
	}
}

func TestBatchCurrentState(t *testing.T) {
	for _, tc := range []struct {
		status string
		done   bool
		want   string
	}{{"completed", true, "unchanged"}, {"intake", false, "blocked"}, {"backlog", false, "blocked"}, {"notStarted", false, "pending"}} {
		item := WorkBatchItem{Action: "DONE", Status: "pending"}
		previewBatchItem(&item, userapi.Work{IsDone: tc.done, Status: &userapi.WorkStatus{StatusType: tc.status}})
		if item.Status != tc.want {
			t.Fatalf("%s: %+v", tc.status, item)
		}
	}
}

func TestBatchDetailTimePrecision(t *testing.T) {
	const ref = "2026-12-19T15:18:19.953777Z"
	for detail, want := range map[string]bool{ref: true, "2026-12-19T15:18:19.953Z": true, "2026-12-19T15:18:19.954Z": false, "2026-12-19T15:18:19.953776Z": false, "bad": false} {
		if sameBatchVersion(detail, ref) != want {
			t.Errorf("unexpected comparison for %s", detail)
		}
	}
}

func TestWorkBatchUpdateBindsAllFieldsAndReceipts(t *testing.T) {
	member, label, priority, score := "id:mem", "qa", "prio", 3.5
	svc, f := newWorkBatchFixture(t, func(_ *workBatchFixture, _ http.ResponseWriter, c userauth.WorkChange) bool {
		if c.Action != "UPDATE" || c.AddMember == nil || *c.AddMember != "mem" || c.RemoveLabel == nil || *c.RemoveLabel != "label-id" || c.PriorityID == nil || *c.PriorityID != priority || c.PriorityScore == nil || *c.PriorityScore != score {
			t.Errorf("unexpected fields: %+v", c.WorkFields)
		}
		return false
	})
	q := WorkBatchRequest{WorkspaceID: "workspace-one", TeamID: "team-one", Action: "UPDATE", Targets: []string{"task-one", "task-two"}, Key: "example", Changes: userauth.WorkFields{AddMember: &member, RemoveLabel: &label, PriorityID: &priority, PriorityScore: &score}}
	ambiguous := q
	name := "Same"
	ambiguous.Changes.AddMember = &name
	if _, err := svc.WorkBatch(t.Context(), ambiguous, ""); err == nil || len(f.attempts) != 0 {
		t.Fatal("ambiguous selection allowed")
	}
	p, e := svc.WorkBatch(t.Context(), q, "")
	if e != nil || len(p.Items) != 2 || p.Changes == nil || p.Items[0].Status != "pending" || len(f.attempts) > 0 {
		t.Fatalf("preview %+v %v", p, e)
	}
	score = 4
	if _, e := svc.WorkBatch(t.Context(), q, p.Confirmation); !errors.Is(e, userapi.ErrConflict) || len(f.attempts) > 0 {
		t.Fatalf("modified edit: %v", e)
	}
	score = 3.5
	saved, e := svc.WorkBatch(t.Context(), q, p.Confirmation)
	if e != nil || len(f.receipts) != 2 || saved.Items[1].Status != "saved" {
		t.Fatalf("%+v %v", saved, e)
	}
	retry, e := svc.WorkBatch(t.Context(), q, "")
	if e != nil || retry.Items[0].Status != "already_saved" {
		t.Fatalf("%+v %v", retry, e)
	}
	score = 0
	other, e := svc.WorkBatch(t.Context(), q, "")
	if e != nil || other.Items[0].Status != "pending" || other.Items[0].RequestKey == p.Items[0].RequestKey {
		t.Fatalf("stale receipt %+v %v", other, e)
	}
}
