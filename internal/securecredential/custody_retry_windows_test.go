package securecredential

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Send a late 401 or 503 to a real registered CLI after the test process has
// exchanged the loopback access item. There is no primary or renewal secret.
func TestRegisteredWindowsLateRead401(t *testing.T) {
	testRegisteredWindowsReadRetry(t, http.StatusUnauthorized)
}

func TestRegisteredWindowsLateRead503(t *testing.T) {
	testRegisteredWindowsReadRetry(t, http.StatusServiceUnavailable)
}

func testRegisteredWindowsReadRetry(t *testing.T, status int) {
	t.Helper()
	cli := os.Getenv("RIIDO_TEST_REGISTERED_CLI")
	if cli == "" {
		t.Skip("requires the signed registration fixture")
	}
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("RUNNER_OS") != "Windows" || installedWindowsImage(cli, "riido.exe") != nil {
		t.Fatal("requires the disposable Windows registration")
	}
	t.Setenv("RIIDO_TEST_REGISTERED_CLI", "")
	for _, origin := range []string{"browser", "desktop"} {
		t.Run(origin+"/denied", func(t *testing.T) { testRegisteredWindowsDenial(t, cli, origin, status) })
		for _, mode := range []string{"same-login", "changed-login", "expired-replacement"} {
			t.Run(origin+"/"+mode, func(t *testing.T) {
				var calls atomic.Int32
				api := httptest.NewUnstartedServer(nil)
				resource := "http://" + api.Listener.Addr().String()
				api.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					n := calls.Add(1)
					var body struct{ Query string }
					if r.Method != http.MethodPost || r.URL.Path != "/graphql" || json.NewDecoder(r.Body).Decode(&body) != nil ||
						!strings.Contains(body.Query, "getMyAccountInfo") || strings.Contains(body.Query, "mutation") {
						t.Error("unexpected request")
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					if n == 1 && r.Header.Get("Authorization") == "Bearer fixture-"+origin {
						session := "test-" + origin
						if mode != "same-login" {
							session = "replacement-" + origin
						}
						ttl := time.Hour
						if mode == "expired-replacement" {
							ttl = -time.Hour
						}
						if err := writeFixtureAccess(resource, origin, session, "rotated-"+origin, ttl); err != nil {
							t.Error("could not exchange fixture access")
							w.WriteHeader(http.StatusBadRequest)
							return
						}
						w.Header().Set("Retry-After", "0")
						w.WriteHeader(status)
						return
					}
					if n != 2 || mode != "same-login" || r.Header.Get("Authorization") != "Bearer rotated-"+origin {
						t.Error("unexpected retry or identity")
						w.WriteHeader(http.StatusForbidden)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = fmt.Fprintf(w, `{"data":{"getMyAccountInfo":{"id":"%s","username":"Fixture","email":"fixture@example.test"}}}`, origin)
				})
				api.Start()
				defer api.Close()
				t.Setenv("RIIDO_CLI_API_URL", resource)
				fixtureAccessSlot(t, resource, origin)(time.Hour)
				ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
				defer cancel()
				out, err := exec.CommandContext(ctx, filepath.Clean(cli), "whoami", "--profile", "local", "--auth-origin", origin, "--no-input", "--json").Output()
				var result struct {
					Data     struct{ Identity struct{ ID string } }
					Error    struct{ Code string }
					Warnings []struct{ Code string }
				}
				if ctx.Err() != nil || json.Unmarshal(out, &result) != nil {
					t.Fatal("missing noninteractive result")
				}
				if mode != "same-login" {
					changed := false
					for _, warning := range result.Warnings {
						if warning.Code == "SESSION_CHANGED" {
							changed = true
						}
					}
					if err == nil || result.Data.Identity.ID != "" || calls.Load() != 1 || result.Error.Code != "AUTH_REQUIRED" || !changed {
						t.Fatalf("login switch not reported: requests=%d code=%s", calls.Load(), result.Error.Code)
					}
				} else if err != nil || result.Data.Identity.ID != origin || calls.Load() != 2 {
					t.Fatalf("same login was not reused: requests=%d code=%s", calls.Load(), result.Error.Code)
				}
			})
		}
	}
}

// No primary exists. After the first process receives a 401, a separate
// noninteractive process must stop locally instead of resending the bearer.
func testRegisteredWindowsDenial(t *testing.T, cli, origin string, first int) {
	t.Helper()
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" || r.Header.Get("Authorization") != "Bearer fixture-"+origin {
			t.Error("unexpected operation")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(first)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer api.Close()
	t.Setenv("RIIDO_CLI_API_URL", api.URL)
	fixtureAccessSlot(t, api.URL, origin)(time.Hour)
	want := int32(1)
	if first == http.StatusServiceUnavailable {
		want = 2
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	for i := 1; i <= 2; i++ {
		out, err := exec.CommandContext(ctx, filepath.Clean(cli), "whoami", "--profile", "local", "--auth-origin", origin, "--no-input", "--json").Output()
		var result struct {
			Data  struct{ Identity struct{ ID string } }
			Error struct{ Code string }
		}
		if ctx.Err() != nil || err == nil || json.Unmarshal(out, &result) != nil || result.Data.Identity.ID != "" || result.Error.Code == "" || calls.Load() != want {
			t.Fatalf("attempt=%d requests=%d code=%s", i, calls.Load(), result.Error.Code)
		}
		if i == 2 && result.Error.Code != "AUTH_REQUIRED" {
			t.Fatalf("second process did not require login: %s", result.Error.Code)
		}
	}
}
