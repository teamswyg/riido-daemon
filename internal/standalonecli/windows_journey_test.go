package standalonecli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type journeyStore struct {
	*testStore
	slots map[string]*testStore
}

func (s *journeyStore) workspaceWriteStore(workspace, parent, scope string) (userauth.CredentialStore, error) {
	if workspace != "workspace-one" || parent != "parent-login" || s.slots[scope] == nil {
		return nil, errors.New("unexpected approval slot")
	}
	return s.slots[scope], nil
}

// Use the normal origin mapping with a closed transport. No HTTP request leaves the test.
func TestWindowsWorkToFirstReply(t *testing.T) {
	for _, phase := range []string{"normal", "before_accept", "after_accept", "lost_response"} {
		t.Run(phase, func(t *testing.T) { verifyWindowsWorkToFirstReply(t, phase) })
	}
}

func verifyWindowsWorkToFirstReply(t *testing.T, phase string) {
	t.Helper()
	const api = "https://monolith.api.riido.io"
	const control = "https://staging.ai-api.riido.io"
	const version = "2026-12-03T10:11:12.123456Z"
	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"cliGrantId":"parent-login"}`))
	read := userauth.Credential{TokenType: "Bearer", SessionID: "read-fixture", AccessToken: "fixture." + claims + ".fixture", RefreshToken: "read-fixture", ExpiresAt: time.Now().Add(time.Hour)}
	grant := func(scope string) *testStore {
		return &testStore{present: true, credential: userauth.Credential{TokenType: "Bearer", SessionID: "session-" + scope, AccessToken: "approved-" + scope, RefreshToken: "refresh-" + scope, Scope: scope, ExpiresAt: read.ExpiresAt}}
	}
	store := &journeyStore{testStore: &testStore{present: true, credential: read}, slots: map[string]*testStore{
		userauth.WorkWriteScope: grant(userauth.WorkWriteScope), userauth.AgentExecuteScope: {},
	}}
	suffix := strings.Repeat("A", 43)
	var ticket, digest string
	var saves, tickets, attempts, starts int
	var savedTitle string
	transport := protectedRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.Body != nil {
			defer r.Body.Close()
		}
		want := read.AccessToken
		status := http.StatusOK
		var body string
		switch r.Method + " " + r.URL.String() {
		case "POST " + api + "/graphql":
			var req struct {
				Query     string
				Variables struct {
					Input                              json.RawMessage
					ComponentID, TeamID, Reference     string
					ReadSessionID, ThreadID, TaskID    string
					ContentDigest, WorkspaceID, Action string
					ExpectedUserID, IdempotencyKey     string
				}
			}
			raw, e := io.ReadAll(r.Body)
			if e != nil || json.Unmarshal(raw, &req) != nil {
				t.Fatal("invalid GraphQL request")
			}
			v := req.Variables
			switch {
			case strings.Contains(req.Query, "getMyAccountInfo"):
				body = `{"data":{"getMyAccountInfo":{"id":"user-one"}}}`
			case strings.Contains(req.Query, "resolveCLIWorkReference") && v.Reference == "RD-22":
				body = `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","teamId":"team-one","id":"task-one","key":"RD-22","keyNumber":"22","componentType":"task","updatedAt":"` + version + `"}}}`
			case strings.Contains(req.Query, "applyCLIWorkChange"):
				want = "approved-" + userauth.WorkWriteScope
				var save userauth.WorkChange
				if json.Unmarshal(v.Input, &save) != nil || save.Action != "UPDATE" || save.Title == nil ||
					save.ExpectedUserID != "user-one" || save.ParentGrantID != "parent-login" ||
					save.WorkspaceID != "workspace-one" || save.TeamID != "team-one" || save.ComponentID != "task-one" ||
					save.ExpectedUpdatedAt != version || save.Key != "title-once" {
					t.Fatal("incorrect task revision or owner")
				}
				saves++
				savedTitle = *save.Title
				body = `{"data":{"applyCLIWorkChange":"task-one"}}`
			case strings.Contains(req.Query, "getComponent(") && v.ComponentID == "task-one" && v.TeamID == "team-one":
				body = fmt.Sprintf(`{"data":{"getComponent":{"id":"task-one","workspaceId":"workspace-one","componentType":"task","title":%q,"componentMembers":[],"componentLabels":[]}}}`, savedTitle)
			case strings.Contains(req.Query, "createCLISessionWriteTicket"):
				want = "approved-" + userauth.AgentExecuteScope
				if v.WorkspaceID != "workspace-one" || v.ExpectedUserID != "user-one" || v.IdempotencyKey != "start-once" ||
					v.Action != "agent-start" || v.ReadSessionID != "parent-login" ||
					v.ThreadID != "agent-one" || v.TaskID != "task-one" ||
					v.ContentDigest == "" || strings.Contains(string(raw), "확인") {
					t.Fatal("incorrect execution ticket binding")
				}
				if tickets != 0 && digest != v.ContentDigest {
					t.Fatal("retry changed the execution digest")
				}
				digest = v.ContentDigest
				tickets++
				ticket = "riido_cli_session_v1_" + base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{byte(tickets)}, 32))
				body = `{"data":{"createCLISessionWriteTicket":"` + ticket + `"}}`
			default:
				t.Fatal("unexpected GraphQL operation")
			}
		case "POST " + api + "/oauth/cli/agent-read-tickets", "POST " + api + "/oauth/cli/thread-read-tickets":
			var target map[string]string
			if json.NewDecoder(r.Body).Decode(&target) != nil || len(target) != 2 || target["workspace_id"] != "workspace-one" || target["task_id"] != "task-one" {
				t.Fatal("incorrect read ticket target")
			}
			kind := "agent"
			if strings.HasSuffix(r.URL.Path, "/thread-read-tickets") {
				kind = "thread"
			}
			body = fmt.Sprintf(`{"schema_version":"riido-cli-%s-read.v1","access_token":"riido_cli_%s_v1_%s","token_type":"Bearer","resource":"%s","purpose":"task_%ss_read","expires_at":%q}`, kind, kind, suffix, control, kind, time.Now().UTC().Add(time.Minute).Format(time.RFC3339))
		case "GET " + control + "/v1/cli/workspaces/workspace-one/tasks/task-one/agents/agent-one":
			want = "riido_cli_agent_v1_" + suffix
			body = `{"agent":{"agent_id":"agent-one","name":"Agent","role_status":"missing","work_status":"idle","runtime":{"connection":"online"},"callable":true},"fetched_at":"2026-11-01T00:00:00Z","policy_checked":false}`
		case "POST " + control + "/v1/cli/agent-execution":
			want = ticket
			var exec userauth.AgentExecution
			if json.NewDecoder(r.Body).Decode(&exec) != nil || tickets != attempts+1 || exec.TaskID != "task-one" ||
				exec.WorkspaceID != "workspace-one" || exec.TeamID != "team-one" ||
				exec.AgentID != "agent-one" || exec.Message != "확인" ||
				exec.Action != "agent-start" || exec.Key != "start-once" {
				t.Fatal("wrong execution request")
			}
			attempts++
			if attempts == 1 && phase != "normal" {
				if phase != "before_accept" {
					starts++
				}
				status, body = http.StatusServiceUnavailable, "{}"
				break
			}
			starts++
			status = http.StatusAccepted
			body = `{"task_id":"task-one","thread_id":"thread-one","agent_id":"agent-one","assignment_id":"assignment-one","run_id":"run-one","assignment_state":"queued","work_status":"queued"}`
		case "GET " + control + "/v3/client/workspaces/workspace-one/ai-agent/tasks/task-one/threads":
			want = "riido_cli_thread_v1_" + suffix
			if starts == 0 && phase == "before_accept" {
				body = `{"schema_version":"riido-ai-server.v1","task_id":"task-one","assigned_agent_ids":[],"threads":[],"agent_snapshots":{}}`
				break
			}
			if starts != 1 {
				t.Fatal("expected exactly one execution before reading the reply")
			}
			body = `{"schema_version":"riido-ai-server.v1","task_id":"task-one","assigned_agent_ids":["agent-one"],"threads":[{"thread_id":"thread-one","conversation_id":"conversation-one","task_id":"task-one","agent_id":"agent-one","agent_snapshot_id":"snapshot-one","run_id":"run-one","assignment_id":"assignment-one","work_status":"done","assignment_state":"completed","messages":[{"message_id":"reply-one","role":"agent","run_id":"run-one","seq":2,"result_message":"확인"}]}],"agent_snapshots":{"snapshot-one":{"agent_id":"agent-one","workspace_id":"workspace-one","name":"에이전트"}}}`
		default:
			t.Fatalf("unexpected endpoint %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+want || r.Header.Get("Cookie") != "" {
			t.Fatal("wrong credential for endpoint")
		}
		if phase == "lost_response" && status == http.StatusServiceUnavailable {
			return nil, io.ErrUnexpectedEOF
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": []string{"application/json"}}}, nil
	})
	config := Config{APIOrigin: api, HTTPClient: &http.Client{Transport: transport}, Store: store}
	s, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	title := "테스트 작업"
	id, err := s.ChangeWork(ctx, "UPDATE", "workspace-one", "team-one", "title-once", userapi.WorkReferenceRequest{Reference: "RD-22"}, userapi.WorkReferenceRequest{}, userauth.WorkFields{Title: &title})
	if err != nil || id != "task-one" || saves != 1 {
		t.Fatalf("save: %v", err)
	}
	work, err := s.Work(ctx, id, "team-one")
	if err != nil || work.ID != id || work.Title != title {
		t.Fatalf("readback: %v", err)
	}
	in := userauth.AgentExecution{WorkspaceID: "workspace-one", TeamID: "team-one", TaskID: "RD-22", AgentID: "agent-one", Action: "agent-start", Message: "확인", Key: "start-once"}
	preview, err := s.ExecuteAgent(ctx, in, true)
	if err != nil || !preview.DryRun || preview.PreviewOffline ||
		preview.Execution.TaskID != id || tickets != 0 || starts != 0 {
		t.Fatalf("preview: %v", err)
	}
	if _, err = s.ExecuteAgent(ctx, in, false); !errors.Is(err, ErrWriteConsentRequired) || tickets != 0 || starts != 0 {
		t.Fatalf("missing execution consent: %v", err)
	}
	store.slots[userauth.AgentExecuteScope] = grant(userauth.AgentExecuteScope)
	result, err := s.ExecuteAgent(ctx, in, false)
	wantAttempts := 1
	run := result.Execution
	if phase != "normal" {
		code := "RUN_UNAVAILABLE"
		if phase == "lost_response" {
			code = "HTTP_ERROR"
		}
		var remote *userauth.Error
		if !errors.As(err, &remote) || remote.Code != code || run.RunID != "" || run.AssignmentID != "" || attempts != 1 || tickets != 1 {
			t.Fatalf("ambiguous start: %v, attempts=%d tickets=%d", err, attempts, tickets)
		}
		s, err = New(config)
		if err != nil {
			t.Fatal(err)
		}
		history, e := s.Threads(ctx, in.WorkspaceID, id)
		if e != nil || history == nil || len(history.Threads) != starts || attempts != 1 || tickets != 1 {
			t.Fatalf("read-only history after ambiguous start: %v", e)
		}
		if phase == "before_accept" {
			// Only the fixture knows this request never reached the queue.
			if starts != 0 {
				t.Fatal("unexpected assignment")
			}
			wantAttempts++
			result, err = s.ExecuteAgent(ctx, in, false)
			run = result.Execution
		} else {
			if starts != 1 {
				t.Fatal("expected one accepted assignment")
			}
			original := history.Threads[0]
			run = userauth.AgentResult{TaskID: original.TaskID, AgentID: original.AgentID, ThreadID: original.ThreadID, AssignmentID: original.AssignmentID, RunID: original.RunID}
		}
	}
	if err != nil || run.AssignmentID != "assignment-one" || run.RunID != "run-one" ||
		run.TaskID != id || run.AgentID != in.AgentID || run.ThreadID != "thread-one" {
		t.Fatalf("assignment: %v", err)
	}
	reply, err := s.Thread(ctx, in.WorkspaceID, id, run.ThreadID)
	if err != nil || reply == nil || reply.Thread.RunID != run.RunID ||
		reply.Thread.AssignmentID != run.AssignmentID || len(reply.Thread.Messages) != 1 ||
		reply.Thread.Messages[0].RunID != run.RunID || reply.Thread.Messages[0].ResultMessage != "확인" ||
		starts != 1 || attempts != wantAttempts || tickets != wantAttempts || saves != 1 {
		t.Fatalf("reply: %v", err)
	}
}
