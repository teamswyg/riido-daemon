//go:build !windows

package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

// Exercise the real signal handler in a child so a regression cannot interrupt the test runner.
func TestResourceDownloadInterruptRemovesTemporaryFile(t *testing.T) {
	const env = "RIIDO_DOWNLOAD_INTERRUPT_TEST_DIR"
	if dir := os.Getenv(env); dir != "" {
		interrupted := make(chan struct{}, 1)
		svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			p, err := os.FindProcess(os.Getpid())
			if err != nil || p.Signal(os.Interrupt) != nil {
				t.Error("could not interrupt CLI")
				return
			}
			select {
			case <-r.Context().Done():
				interrupted <- struct{}{}
			case <-time.After(5 * time.Second):
				t.Error("request did not stop")
			}
		})
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
		if runResource(h.io, []string{"download", "--work", "work-one", "--team-id", "team-one", "--file-id", "file-one", "--output", filepath.Join(dir, "report"), "--overwrite", "--json"}) == nil {
			t.Fatal("interrupt unexpectedly succeeded")
		}
		select {
		case <-interrupted:
		case <-time.After(6 * time.Second):
			t.Fatal("did not observe HTTP cancellation", h.stderr.String())
		}
		return
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "report")
	if err := os.WriteFile(out, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-test.run=^TestResourceDownloadInterruptRemovesTemporaryFile$")
	cmd.Env = append(os.Environ(), env+"="+dir)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("interrupted CLI failed cleanup: %v %s", err, output)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatal("partial file retained", entries, err)
	}
	b, err := os.ReadFile(out)
	if err != nil || string(b) != "old" {
		t.Fatal("original file changed", err)
	}
}
