//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Run against the actual executable so process exits, pipes and CLI dispatch
// are exercised together. The same test can run against a release package.
func TestScriptOutputContract(t *testing.T) {
	bin := os.Getenv("RIIDO_TEST_CLI_BINARY")
	if bin == "" {
		bin = filepath.Join(t.TempDir(), "riido")
		build := exec.Command("go", "build", "-o", bin, "./cmd/riido")
		build.Dir = "../.."
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build CLI: %v\n%s", err, out)
		}
	} else if !filepath.IsAbs(bin) {
		t.Fatal("RIIDO_TEST_CLI_BINARY must be an absolute path")
	}
	home := t.TempDir()
	run := func(t *testing.T, env []string, wantExit int, args ...string) (string, string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = home
		cmd.Env = append([]string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "TERM=dumb"}, env...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if ctx.Err() != nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != wantExit {
			t.Fatalf("%v: want exit %d, got %v\nstdout: %s\nstderr: %s", args, wantExit, err, stdout.String(), stderr.String())
		}
		return stdout.String(), stderr.String()
	}
	search := []string{"work", "search", "--workspace", "ws-1", "--query", "QA", "--limit", "0"}
	t.Run("usage text on stderr", func(t *testing.T) {
		stdout, stderr := run(t, nil, 2, search...)
		if stdout != "" || !strings.Contains(stderr, "code=USAGE") {
			t.Fatalf("stdout=%q stderr=%q", stdout, stderr)
		}
	})
	t.Run("usage JSON on stdout", func(t *testing.T) {
		stdout, stderr := run(t, nil, 2, append(search, "--json")...)
		checkScriptEnvelope(t, stdout, stderr, "USAGE")
	})
	t.Run("write preview", func(t *testing.T) {
		stdout, stderr := run(t, nil, 0, "work", "create", "--workspace", "ws-1", "--team-id", "team-1", "--title", "QA", "--dry-run", "--no-input", "--json")
		data := checkScriptEnvelope(t, stdout, stderr, "")
		var preview struct {
			DryRun                      bool
			Action, WorkspaceID, TeamID string
			Changes                     struct{ Title string }
		}
		if err := json.Unmarshal(data, &preview); err != nil || !preview.DryRun || preview.Action != "create" || preview.WorkspaceID != "ws-1" || preview.TeamID != "team-1" || preview.Changes.Title != "QA" {
			t.Fatalf("write preview: %s (%v)", data, err)
		}
	})
	for _, tc := range []struct {
		name, code string
		exit       int
	}{
		{"empty comments", "", 0},
		{"authentication required", "AUTH_REQUIRED", 3},
		{"permission denied", "PERMISSION_DENIED", 4},
		{"revision conflict", "CONFLICT", 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			socket, served := scriptBroker(t, tc.code)
			env := []string{"RIIDO_DAEMON_SOCKET=" + socket, "RIIDO_RUN_TOKEN=script-fixture", "RIIDO_TASK_ID=RIID-1", "RIIDO_WORKSPACE_ID=ws-1"}
			stdout, stderr := run(t, env, tc.exit, "work", "comments", "RIID-1", "--json", "--no-input")
			if err := <-served; err != nil {
				t.Fatal(err)
			}
			data := checkScriptEnvelope(t, stdout, stderr, tc.code)
			if tc.code == "" {
				var result struct{ Comments []json.RawMessage }
				if err := json.Unmarshal(data, &result); err != nil || result.Comments == nil || len(result.Comments) != 0 {
					t.Fatalf("empty comments: %s (%v)", data, err)
				}
			}
		})
	}
}

func checkScriptEnvelope(t *testing.T, stdout, stderr, code string) json.RawMessage {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(stdout), &fields); err != nil || stderr != "" {
		t.Fatalf("want one JSON object on stdout: %v; stdout=%q stderr=%q", err, stdout, stderr)
	}
	for _, key := range []string{"schema_version", "request_id", "data", "sources", "warnings", "page", "error"} {
		if _, ok := fields[key]; !ok {
			t.Fatalf("missing %s in %s", key, stdout)
		}
	}
	var requestID string
	if string(fields["schema_version"]) != `"1"` || json.Unmarshal(fields["request_id"], &requestID) != nil || requestID == "" {
		t.Fatalf("invalid envelope header: %s", stdout)
	}
	if code == "" {
		if string(fields["error"]) != "null" {
			t.Fatalf("unexpected error: %s", fields["error"])
		}
	} else {
		var failure struct {
			Code, Message string
			RequestID     string `json:"request_id"`
			Retryable     *bool
		}
		if err := json.Unmarshal(fields["error"], &failure); err != nil || failure.Code != code || failure.RequestID != requestID || failure.Message == "" || failure.Retryable == nil || string(fields["data"]) != "null" {
			t.Fatalf("want %s error envelope: %s", code, stdout)
		}
	}
	return fields["data"]
}

func scriptBroker(t *testing.T, code string) (string, <-chan error) {
	t.Helper()
	// macOS Unix socket paths must fit in sockaddr_un even on CI workers.
	dir, err := os.MkdirTemp("/tmp", "riido-output-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "broker.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Net: "unix", Name: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	if err := listener.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			done <- err
			return
		}
		var req struct {
			Method, Command string
			RequestID       string `json:"request_id"`
		}
		if err := json.NewDecoder(conn).Decode(&req); err != nil {
			done <- err
			return
		}
		if req.Method != "context_read" || req.Command != "work comments" || req.RequestID == "" {
			done <- fmt.Errorf("unexpected request: %+v", req)
			return
		}
		reply := map[string]any{"schema_version": "1", "request_id": req.RequestID, "data": map[string]any{"comments": []any{}}, "sources": []any{}, "warnings": []any{}, "page": nil, "error": nil}
		if code != "" {
			reply["data"] = nil
			reply["error"] = map[string]any{"code": code, "message": "fixture", "retryable": false, "request_id": req.RequestID}
		}
		done <- json.NewEncoder(conn).Encode(reply)
	}()
	return path, done
}
