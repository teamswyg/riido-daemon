package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func TestAttachmentSavePublishesOnlyCompleteFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out")
	write := func(w io.Writer) (userapi.Attachment, error) {
		_, err := io.WriteString(w, "new")
		return userapi.Attachment{Name: "../../other", Size: 3}, err
	}
	check := func(want string) {
		t.Helper()
		b, err := os.ReadFile(path)
		list, e := os.ReadDir(dir)
		if err != nil || e != nil || string(b) != want || len(list) != 1 {
			t.Fatal(err, e, string(b), list)
		}
	}
	if _, err := saveAttachment(t.Context(), path, false, write); err != nil {
		t.Fatal(err)
	}
	check("new")
	if _, err := saveAttachment(t.Context(), path, false, func(io.Writer) (userapi.Attachment, error) {
		t.Fatal("called without overwrite")
		return userapi.Attachment{}, nil
	}); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err := saveAttachment(ctx, path, true, func(w io.Writer) (userapi.Attachment, error) { v, e := write(w); cancel(); return v, e }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	check("old")
	if _, err := saveAttachment(t.Context(), path, true, func(w io.Writer) (userapi.Attachment, error) {
		_, _ = write(w)
		return userapi.Attachment{}, io.ErrUnexpectedEOF
	}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	check("old")
	if _, err := saveAttachment(t.Context(), path, true, write); err != nil {
		t.Fatal(err)
	}
	check("new")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := saveAttachment(t.Context(), path, false, func(w io.Writer) (userapi.Attachment, error) {
		if err := os.WriteFile(path, []byte("race"), 0o600); err != nil {
			t.Fatal(err)
		}
		return write(w)
	}); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	check("race")
}

func TestResourceDownloadValidatesBeforeAuthentication(t *testing.T) {
	file := filepath.Join(t.TempDir(), "existing")
	if err := os.WriteFile(file, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, env := range []map[string]string{nil, {contextcli.EnvRunToken: "agent"}} {
		h := newContextHarness(t, env)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { t.Fatal("unexpected login"); return nil, nil }
		if runResource(h.io, []string{"download", "--work", "work-one", "--team-id", "team-one", "--file-id", "file", "--output", file, "--json"}) == nil || len(h.daemon.requests) != 0 {
			t.Fatal("expected local rejection")
		}
	}
}

func TestAttachmentDeletionRequiresBrowserAndMatchingPreview(t *testing.T) {
	version := strings.Repeat("b", 64)
	const file = "12345000-0000-4000-8000-000000009115"
	calls := 0
	svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var op struct {
			Query     string
			Variables map[string]string
		}
		if json.NewDecoder(r.Body).Decode(&op) != nil || !strings.Contains(op.Query, "download:false") || strings.Contains(op.Query, "mutation") || op.Variables["file"] != file || op.Variables["work"] != "work-one" || op.Variables["team"] != "team-one" {
			t.Error("unexpected preview or destructive operation")
		}
		fmt.Fprintf(w, `{"data":{"getCLIAttachment":{"id":%q,"title":"제목","fileName":"report.txt","fileSize":10,"version":%q,"completed":%t}}}`, file, version, op.Variables["version"] == version)
	})
	for _, tc := range []struct{ flags, want string }{
		{"", "report.txt"}, {"--version " + version + " --status", "completed"}, {"--confirm", ""}, {"--version " + version + " --status --confirm", ""}, {"--version bad --confirm", ""},
	} {
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
		args := append([]string{"delete", "--work", "work-one", "--team-id", "team-one", "--file-id", file, "--json"}, strings.Fields(tc.flags)...)
		before := calls
		err := runResource(h.io, args)
		if tc.want == "" {
			if err == nil || calls != before {
				t.Fatal(tc, err, calls)
			}
			continue
		}
		var response struct {
			Data struct {
				Completed *bool
				File      struct {
					Completed *bool
					FileName  string
					Version   string
				}
			}
		}
		if err != nil || json.Unmarshal(h.stdout.Bytes(), &response) != nil || response.Data.Completed == nil || *response.Data.Completed != (tc.want == "completed") || response.Data.File.Completed == nil || *response.Data.File.Completed != *response.Data.Completed || response.Data.File.FileName != "report.txt" || response.Data.File.Version != version || calls != before+1 {
			t.Fatal(tc, err, h.stdout.String(), h.stderr.String())
		}
		agent := newContextHarness(t, map[string]string{contextcli.EnvRunToken: "agent"})
		agent.io.userSession = h.io.userSession
		if runResource(agent.io, args) == nil || calls != before+1 {
			t.Fatal("agent reached user file")
		}
	}
}
