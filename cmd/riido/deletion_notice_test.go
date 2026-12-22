package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// A browser decision can arrive after the terminal stops waiting. Exercise
// both sides of the polling deadline without launching a browser or sleeping.
func TestDeletionNoticeAndLateConfirmation(t *testing.T) {
	for _, kind := range []string{"item", "attachment"} {
		t.Run(kind, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				checkDeletionNotice(t, kind)
			})
		})
	}
}

func checkDeletionNotice(t *testing.T, kind string) {
	t.Helper()
	version := strings.Repeat("b", 64)
	const file = "12345000-0000-4000-8000-000000009115"
	completed := false
	opens := 0
	client := &http.Client{Transport: threadCLITransport(func(r *http.Request) (*http.Response, error) {
		var op struct{ Query string }
		if err := json.NewDecoder(r.Body).Decode(&op); err != nil || !strings.HasPrefix(op.Query, "query ") {
			t.Fatal("expected a read", err)
		}
		var body string
		switch {
		case kind == "item" && strings.Contains(op.Query, "cliPermanentDeletionCompleted("):
			body = fmt.Sprintf(`{"data":{"cliPermanentDeletionCompleted":%t}}`, completed)
		case kind == "item" && strings.Contains(op.Query, "previewCLIPermanentDeletion("):
			body = fmt.Sprintf(`{"data":{"previewCLIPermanentDeletion":{"targetId":"target","version":%q,"total":1,"outsideTrash":0,"items":[{"id":"target","kind":"task","title":"QA","inTrash":true}]}}}`, version)
		case kind == "attachment" && strings.Contains(op.Query, "getCLIAttachment("):
			body = fmt.Sprintf(`{"data":{"getCLIAttachment":{"id":%q,"title":"QA","fileName":"qa.txt","fileSize":39,"version":%q,"completed":%t}}}`, file, version, completed)
		default:
			t.Fatal("unexpected query", op.Query)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	service, err := standalonecli.New(standalonecli.Config{
		APIOrigin: "https://monolith.api.riido.io", HTTPClient: client,
		Store: &cliMemoryStore{present: true, credential: userauth.Credential{SessionID: "fixture-session", AccessToken: "fixture-access", RefreshToken: "fixture-refresh", TokenType: "Bearer", ExpiresAt: time.Now().Add(time.Hour)}},
		OpenBrowser: func(_ context.Context, address string) error {
			if !strings.HasPrefix(address, "https://staging.v2.app.riido.io/oauth/cli/permanent-deletion?") || strings.Contains(address, "file=") != (kind == "attachment") {
				t.Fatal(address)
			}
			opens++
			return nil
		},
		OnApprovalWait: func() { t.Fatal("duplicate login notice") },
	})
	if err != nil {
		t.Fatal(err)
	}
	invoke := func(status bool, flags ...string) (string, string) {
		t.Helper()
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
		args := []string{"--profile", "staging", "--version", version, "--timeout", "3s"}
		args = append(args, flags...)
		if status {
			args = append(args, "--status")
		}
		var e error
		if kind == "item" {
			e = runWork(h.io, append([]string{"delete", "target", "--workspace", "ws"}, args...))
		} else {
			if !status {
				args = append(args, "--confirm")
			}
			e = runResource(h.io, append([]string{"delete", "--work", "work-one", "--team-id", "team-one", "--file-id", file}, args...))
		}
		if e != nil {
			t.Fatal(e, h.stderr.String())
		}
		return h.stdout.String(), h.stderr.String()
	}
	out, notice := invoke(false, "--no-input")
	if opens != 0 || notice != "" || !strings.Contains(out, "아래 링크") || !strings.Contains(out, "--status") || !strings.Contains(out, "https://staging.v2.app.riido.io/") || strings.Contains(out, "못했습니다") {
		t.Fatalf("manual handoff opened=%d out=%q notice=%q", opens, out, notice)
	}
	out, notice = invoke(false)
	if opens != 1 || strings.Count(notice, "\n") != 1 || !strings.Contains(notice, "영구 삭제 결과") || strings.Contains(notice, "파일명") != (kind == "attachment") {
		t.Fatalf("launches=%d notice=%q", opens, notice)
	}
	if !strings.Contains(out, "삭제 완료를 확인하지 못했습니다") || !strings.Contains(out, "--status") || strings.Contains(out, "승인되지") {
		t.Fatalf("unconfirmed=%q", out)
	}
	out, notice = invoke(true)
	if opens != 1 || notice != "" || !strings.Contains(out, "삭제 완료를 확인하지 못했습니다") || !strings.Contains(out, "--status") || strings.Contains(out, "https://") {
		t.Fatalf("pending status opened=%d out=%q notice=%q", opens, out, notice)
	}
	completed = true
	out, notice = invoke(true)
	if opens != 1 || notice != "" || !strings.Contains(out, map[string]string{"item": "영구 삭제가 완료됐습니다.", "attachment": "삭제 완료"}[kind]) || strings.Contains(out, "--status") || strings.Contains(out, "https://") {
		t.Fatalf("status opened=%d out=%q notice=%q", opens, out, notice)
	}
}

func TestDeletionPreviewErrorsThroughWork(t *testing.T) {
	for _, tc := range []struct {
		flags                          []string
		serverCode, wantCode, wantHint string
	}{
		{[]string{"delete-preview", "target", "--version", strings.Repeat("b", 64)}, "conflict", "CONFLICT", "delete-preview --page 1"},
		{[]string{"delete-preview", "target"}, "not_found", "NOT_FOUND", "복원"},
		{[]string{"delete", "target", "--dry-run"}, "not_found", "NOT_FOUND", "복원"},
		{[]string{"delete-preview", "target", "--version", "bad"}, "", "USAGE", "delete-preview"},
		{[]string{"delete-preview", "target", "--version", strings.Repeat("B", 64)}, "", "USAGE", "delete-preview"},
	} {
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
			if tc.serverCode == "" {
				t.Fatal("invalid preview version reached credentials")
			}
			client := &http.Client{Transport: threadCLITransport(func(r *http.Request) (*http.Response, error) {
				var op struct{ Query string }
				if err := json.NewDecoder(r.Body).Decode(&op); err != nil || !strings.HasPrefix(op.Query, "query RiidoCLIPermanentDeletionPreview(") {
					t.Fatal("expected only preview query", err)
				}
				body := fmt.Sprintf(`{"errors":[{"message":"failure","extensions":{"code":%q}}]}`, tc.serverCode)
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			return standalonecli.New(standalonecli.Config{
				APIOrigin: "https://monolith.api.riido.io", HTTPClient: client,
				Store: &cliMemoryStore{present: true, credential: userauth.Credential{SessionID: "fixture-session", AccessToken: "fixture-access", RefreshToken: "fixture-refresh", TokenType: "Bearer", ExpiresAt: time.Now().Add(time.Hour)}},
			})
		}
		err := runWork(h.io, append(tc.flags, "--workspace", "ws", "--json"))
		var got struct {
			Error struct {
				Code      string
				Next      string `json:"next_action"`
				Retryable bool
			}
		}
		if err == nil || json.Unmarshal(h.stdout.Bytes(), &got) != nil || got.Error.Code != tc.wantCode || !strings.Contains(got.Error.Next, tc.wantHint) || got.Error.Retryable {
			t.Errorf("%v: %s", tc.flags, h.stdout.String())
		}
	}
}
