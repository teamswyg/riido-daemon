package securecredential

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Only synthetic access records persist between these test processes. Neither
// a renewal grant nor Windows Hello is used by the disposable registration job.
func TestRegisteredWindowsDenialHandoff(t *testing.T) {
	phase := os.Getenv("RIIDO_TEST_DENIAL_PHASE")
	if phase == "" {
		t.Skip("requires the disposable registration drill")
	}
	cli := os.Getenv("RIIDO_TEST_REGISTERED_CLI")
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("RUNNER_OS") != "Windows" || installedWindowsImage(cli, "riido.exe") != nil {
		t.Fatal("expected a registered CLI in the disposable Windows job")
	}
	t.Setenv("RIIDO_TEST_DENIAL_PHASE", "")
	t.Setenv("RIIDO_TEST_REGISTERED_CLI", "")
	t.Run(phase+"/browser", func(t *testing.T) { checkDenialHandoff(t, cli, phase, "127.0.0.1:36473", "browser", "desktop") })
	t.Run(phase+"/desktop", func(t *testing.T) { checkDenialHandoff(t, cli, phase, "127.0.0.1:36474", "desktop", "browser") })
}

func checkDenialHandoff(t *testing.T, cli, phase, address, denied, other string) {
	t.Helper()
	resource := "http://" + address
	t.Setenv("RIIDO_CLI_API_URL", resource)
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		t.Fatal("could not reserve loopback fixture")
	}
	var calls atomic.Int32
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct{ Query string }
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" || json.NewDecoder(r.Body).Decode(&body) != nil || !strings.Contains(body.Query, "getMyAccountInfo") || strings.Contains(body.Query, "mutation") {
			t.Error("unexpected operation")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.Header.Get("Authorization") {
		case "Bearer fixture-" + denied:
			if phase != "legacy" {
				t.Error("rejected grant sent again")
			}
			w.WriteHeader(http.StatusUnauthorized)
		case "Bearer fixture-" + other:
			if phase == "restored" {
				t.Error("signed-out grant sent again")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"data":{"getMyAccountInfo":{"id":"%s","username":"Fixture","email":"fixture@example.test"}}}`, other)
		default:
			t.Error("unexpected identity")
			w.WriteHeader(http.StatusForbidden)
		}
	})}
	go func() {
		if e := server.Serve(listener); !errors.Is(e, http.ErrServerClosed) {
			t.Error("fixture server failed")
		}
	}()
	defer server.Close()
	for _, origin := range []string{denied, other} {
		key := fixtureSlotKey(resource, origin)
		for _, prefix := range []string{"grant-", "session-"} {
			if _, e := readWindowsSlot(prefix + key); !errors.Is(e, ErrNotFound) {
				t.Fatal("unexpected primary or renewal")
			}
		}
		if phase == "legacy" {
			if _, e := readWindowsSlot("access-" + key); !errors.Is(e, ErrNotFound) {
				t.Fatal("expected an unused access slot")
			}
			if e := writeFixtureAccess(resource, origin, "test-"+origin, "fixture-"+origin, time.Hour); e != nil {
				t.Fatal("cannot seed test access")
			}
		}
	}
	run := func(origin, want string, wantRequests int32, args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		before := calls.Load()
		args = append(args, "--profile", "local", "--auth-origin", origin, "--no-input", "--json")
		out, e := exec.CommandContext(ctx, filepath.Clean(cli), args...).Output()
		var result struct {
			Data *struct {
				Identity   struct{ ID string }
				LoggedOut  bool   `json:"logged_out"`
				AuthOrigin string `json:"auth_origin"`
			}
			Error struct{ Code string }
		}
		if ctx.Err() != nil || json.Unmarshal(out, &result) != nil || calls.Load() != before+wantRequests {
			t.Fatalf("%s %s: exit=%v requests=%d", origin, want, e, calls.Load()-before)
		}
		switch want {
		case "logout":
			if e != nil || result.Data == nil || !result.Data.LoggedOut || result.Data.AuthOrigin != origin {
				t.Fatal("unexpected logout result")
			}
			if _, e := readWindowsSlot("access-" + fixtureSlotKey(resource, origin)); !errors.Is(e, ErrNotFound) {
				t.Fatal("logout retained access")
			}
		case "ok":
			if e != nil || result.Data == nil || result.Data.Identity.ID != origin {
				t.Fatal("unaffected login lost")
			}
		case "blocked":
			if e == nil || result.Data != nil || result.Error.Code == "" || wantRequests == 0 && result.Error.Code != "AUTH_REQUIRED" {
				t.Fatalf("expected blocked read, code=%s", result.Error.Code)
			}
		default:
			t.Fatal("unknown assertion")
		}
	}
	switch phase {
	case "legacy":
		run(denied, "blocked", 1, "whoami")
		run(other, "ok", 1, "whoami")
	case "replacement":
		run(denied, "blocked", 0, "whoami")
		run(other, "ok", 1, "whoami")
		run(other, "logout", 0, "auth", "logout")
		run(other, "blocked", 0, "whoami")
	case "restored":
		run(other, "blocked", 0, "whoami")
		run(denied, "blocked", 0, "whoami")
		run(denied, "logout", 0, "auth", "logout")
	default:
		t.Fatal("unknown phase")
	}
}
