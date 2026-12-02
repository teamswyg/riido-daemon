package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestUserAuthorizationLauncherDispatchInput(t *testing.T) {
	request := userauth.DesktopAuthorizationRequest{Resource: "https://monolith.api.riido.io"}
	desktop, err := request.LaunchURL()
	if err != nil {
		t.Fatal(err)
	}
	browser := "https://riido.example.test/oauth/authorize?state=public&code_challenge=public"
	for _, address := range []string{browser, desktop, "file:///tmp/f", "--help", strings.Repeat("A", 16385), desktop + "#fragment", strings.Replace(desktop, "staging-", "", 1), desktop + "\n", "https://user:password@example.test/", "http://example.test/"} {
		calls := 0
		got := dispatchAuthorizationInput(t.Context(), strings.NewReader(address), func(_ context.Context, s string) error {
			calls++
			if s != address {
				t.Fatal("URI changed")
			}
			return nil
		})
		if address == browser || address == desktop {
			if got != nil || calls != 1 {
				t.Fatalf("valid URI dispatch, calls=%d err=%v", calls, got)
			}
		} else if calls != 0 || !errors.Is(got, standalonecli.ErrBrowserUnavailable) {
			t.Fatalf("invalid URI reached OS, calls=%d err=%v", calls, got)
		}
	}
}

// Run the test binary itself as a deliberately stalled native dispatcher. Its
// receipt is a synthetic URI; no browser, OS prompt or product account is used.
func TestUserAuthorizationLauncherCancelsStalledChild(t *testing.T) {
	const child = "RIIDO_TEST_BLOCKING_URI_DISPATCH"
	if receipt := os.Getenv(child); receipt != "" {
		input, err := io.ReadAll(os.Stdin)
		if err != nil || os.WriteFile(receipt, input, 0o600) != nil {
			os.Exit(2)
		}
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	receipt := filepath.Join(t.TempDir(), "started")
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestUserAuthorizationLauncherCancelsStalledChild$")
	command.Env = append(os.Environ(), child+"="+receipt)
	const address = "https://example.test/authorize?state=fixture"
	done := make(chan error, 1)
	go func() { done <- runAuthorizationProcess(command, address) }()
	for {
		b, err := os.ReadFile(receipt)
		if err == nil && string(b) == address {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("dispatcher exited before receipt: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-done:
		if err == nil || command.ProcessState == nil {
			t.Fatal("cancelled dispatcher was not reaped")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stalled shell handler outlived cancellation")
	}
}
