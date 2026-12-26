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
	browser(time.Hour)
	desktop(time.Hour)
	read("browser", true)
	read("desktop", true)
	logout := func(origin string) {
		t.Helper()
		before := calls.Load()
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, filepath.Clean(cli), "auth", "logout", "--profile", "local", "--auth-origin", origin, "--no-input", "--json")
		raw, err := cmd.Output()
		var result struct {
			Data struct {
				LoggedOut  bool   `json:"logged_out"`
				AuthOrigin string `json:"auth_origin"`
				Credential string `json:"user_credential"`
			}
			Error struct{ Code string }
		}
		if json.Unmarshal(raw, &result) != nil || err != nil || !result.Data.LoggedOut || result.Data.AuthOrigin != origin || result.Data.Credential != "absent" || calls.Load() != before {
			t.Fatalf("%s local logout failed (exit %v, code %s, requests %d)", origin, err, result.Error.Code, calls.Load()-before)
		}
		if _, err := readWindowsSlot("access-" + fixtureSlotKey(api.URL, origin)); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s access slot was not removed", origin)
		}
		read(origin, false)
	}
	logout("browser")
	logout("browser")
	read("desktop", true)
	browser(time.Hour)
	logout("desktop")
	read("browser", true)
	logout("browser")
	read("desktop", false)
	t.Log("Orphaned access cleared across CLI processes for both origins. Repeated logout preserved the other login.")
}

// Stage only short-lived synthetic access records for the ephemeral loopback
// site. The registered CLI has to find them using its normal key derivation.
func fixtureAccessSlot(t *testing.T, resource, origin string) func(time.Duration) {
	t.Helper()
	key := fixtureSlotKey(resource, origin)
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
		if err := writeFixtureAccess(resource, origin, "test-"+origin, "fixture-"+origin, ttl); err != nil {
			t.Fatal(err)
		}
	}
}

func writeFixtureAccess(resource, origin, session, token string, ttl time.Duration) error {
	grant := map[string]any{
		"session_id": session, "access_token": token, "token_type": "Bearer", "scope": "read", "expires_at": time.Now().UTC().Add(ttl),
		"binding": map[string]string{"resource": resource, "client_id": "riido-cli", "account_id": origin, "key_fingerprint": strings.Repeat("a", 64), "auth_origin": origin},
	}
	raw, err := json.Marshal(map[string]any{"schema_version": "riido-cli-access.v1", "grant": grant})
	if err != nil {
		return err
	}
	_, err = windowsCachedAccess(request{Operation: "access-save", Key: fixtureSlotKey(resource, origin)}, raw)
	return err
}

func fixtureSlotKey(resource, origin string) string {
	prefix := "riido-cli:"
	if origin == "desktop" {
		prefix = "riido-cli-desktop:"
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(prefix+resource)))
}

func TestWindowsCustodyMissingDelete(t *testing.T) {
	key := fixtureSlotKey(t.TempDir(), "browser")
	if _, err := readWindowsSlot("grant-" + key); !errors.Is(err, ErrNotFound) {
		t.Fatal("expected an empty test slot")
	}
	noPrompt := func() (*cngAPI, error) {
		t.Fatal("empty slot opened the protected key provider")
		return nil, ErrUnavailable
	}
	req := request{Key: key, Operation: "delete"}
	if _, err := windowsCredentialWithProvider(req, nil, noPrompt); !errors.Is(err, ErrInteractionRequired) {
		t.Fatal("noninteractive protected delete must still be refused")
	}
	req.Interactive = true
	result, err := windowsCredentialWithProvider(req, nil, noPrompt)
	state, ok := result.(map[string]bool)
	if err != nil || !ok || len(state) != 1 || state["present"] {
		t.Fatal("empty slot did not return absent", err)
	}
}
