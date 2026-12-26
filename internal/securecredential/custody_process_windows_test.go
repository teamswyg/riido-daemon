package securecredential

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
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

// Only the disposable registration fixture opts in. No helper test hooks or
// alternate credential transports exist in either product image.
func TestRegisteredWindowsAccessAcrossProcesses(t *testing.T) {
	cli := os.Getenv("RIIDO_TEST_REGISTERED_CLI")
	if cli == "" {
		t.Skip("requires the signed registration fixture")
	}
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("RUNNER_OS") != "Windows" || installedWindowsImage(cli, "riido.exe") != nil {
		t.Fatal("requires the disposable Windows registration")
	}
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct{ Query string }
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" || json.NewDecoder(r.Body).Decode(&body) != nil || !strings.Contains(body.Query, "getMyAccountInfo") || strings.Contains(body.Query, "mutation") {
			t.Error("unexpected request in account-only fixture")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var id string
		switch r.Header.Get("Authorization") {
		case "Bearer fixture-browser":
			id = "browser"
		case "Bearer fixture-desktop":
			id = "desktop"
		default:
			t.Error("unrecognized fixture grant")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"data":{"getMyAccountInfo":{"id":"%s","username":"Fixture","email":"fixture@example.test"}}}`, id)
	}))
	defer api.Close()
	t.Setenv("RIIDO_CLI_API_URL", api.URL)
	t.Setenv("RIIDO_TEST_REGISTERED_CLI", "")
	browser := fixtureAccessSlot(t, api.URL, "browser")
	desktop := fixtureAccessSlot(t, api.URL, "desktop")
	browser(time.Hour)
	desktop(time.Hour)

	read := func(origin string, want bool) {
		t.Helper()
		before := calls.Load()
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, filepath.Clean(cli), "whoami", "--profile", "local", "--auth-origin", origin, "--no-input", "--json")
		raw, err := command.Output()
		if ctx.Err() != nil {
			t.Fatal("noninteractive account read timed out")
		}
		var result struct {
			Data  struct{ Identity struct{ ID string } }
			Error struct{ Code string }
		}
		if json.Unmarshal(raw, &result) != nil {
			t.Fatalf("%s account read did not return JSON (exit %v)", origin, err)
		}
		if want {
			if err != nil || result.Data.Identity.ID != origin || calls.Load() != before+1 {
				t.Fatalf("%s did not reuse the expected access grant (code %s, requests %d)", origin, result.Error.Code, calls.Load()-before)
			}
		} else if err == nil || result.Error.Code != "AUTH_REQUIRED" || calls.Load() != before || result.Data.Identity.ID != "" {
			t.Fatalf("%s should stop before network access (code %s, requests %d)", origin, result.Error.Code, calls.Load()-before)
		}
	}
	for range 2 {
		read("browser", true)
		read("desktop", true)
	}
	browser(-time.Hour)
	read("browser", false)
	read("desktop", true)
	browser(0)
	read("browser", false)
	read("desktop", true)
	desktop(0)
	read("desktop", false)
	t.Log("Six isolated account reads succeeded. Three expired or missing grants stopped before any request.")
}

// Stage only short-lived synthetic access records for the ephemeral loopback
// site. The registered CLI has to find them using its normal key derivation.
func fixtureAccessSlot(t *testing.T, resource, origin string) func(time.Duration) {
	t.Helper()
	prefix := "riido-cli:"
	if origin == "desktop" {
		prefix = "riido-cli-desktop:"
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(prefix+resource)))
	for _, name := range []string{"access-", "grant-", "session-"} {
		if _, err := readWindowsSlot(name + key); !errors.Is(err, ErrNotFound) {
			t.Fatal("expected a fresh fixture slot")
		}
	}
	t.Cleanup(func() {
		if err := setRegistryBinary("access-"+key, nil); err != nil {
			t.Error(err)
		}
	})
	return func(ttl time.Duration) {
		t.Helper()
		if ttl == 0 {
			if _, err := windowsCachedAccess(request{Key: key, Operation: "access-delete"}, nil); err != nil {
				t.Fatal(err)
			}
			return
		}
		grant := map[string]any{
			"session_id": "test-" + origin, "access_token": "fixture-" + origin, "token_type": "Bearer", "scope": "read", "expires_at": time.Now().UTC().Add(ttl),
			"binding": map[string]string{"resource": resource, "client_id": "riido-cli", "account_id": origin, "key_fingerprint": strings.Repeat("a", 64), "auth_origin": origin},
		}
		raw, err := json.Marshal(map[string]any{"schema_version": "riido-cli-access.v1", "grant": grant})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := windowsCachedAccess(request{Operation: "access-save", Key: key}, raw); err != nil {
			t.Fatal(err)
		}
	}
}
