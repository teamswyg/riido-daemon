package securecredential

import (
	"bufio"
	"bytes"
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

// Keep one loopback resource and the same two protected records throughout the
// registration drill. The parent sends only stage names, never executable paths.
func TestRegisteredWindowsUpgradeContinuity(t *testing.T) {
	if os.Getenv("RIIDO_TEST_REGISTERED_UPGRADE") != "1" {
		t.Skip("requires registration drill")
	}
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("RUNNER_OS") != "Windows" {
		t.Fatal("requires disposable Windows runner")
	}
	t.Setenv("RIIDO_TEST_REGISTERED_UPGRADE", "")
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct{ Query string }
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" || json.NewDecoder(r.Body).Decode(&body) != nil || !strings.Contains(body.Query, "getMyAccountInfo") || strings.Contains(body.Query, "mutation") {
			t.Error("unexpected request during upgrade")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		id := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer upgrade-")
		if (id != "browser" && id != "desktop") || r.Header.Get("Authorization") != "Bearer upgrade-"+id {
			t.Error("unknown access record")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"data":{"getMyAccountInfo":{"id":"%s","username":"Fixture","email":"fixture@example.test"}}}`, id)
	}))
	defer api.Close()
	t.Setenv("RIIDO_CLI_API_URL", api.URL)
	stages := bufio.NewScanner(os.Stdin)
	var browser, desktop func(string)
	for _, stage := range []string{"initial", "repeat", "legacy", "rejected-update", "parallel-repeat", "replacement", "rejected-rollback", "interrupted-copy", "interrupted-publish", "restored"} {
		if !stages.Scan() || stages.Text() != stage {
			t.Fatalf("expected registration stage %s", stage)
		}
		root, _, err := windowsImageRegistration("riido.exe")
		cli := filepath.Join(root, "riido.exe")
		if err != nil || installedWindowsImage(cli, "riido.exe") != nil {
			t.Fatalf("%s: invalid active registration", stage)
		}
		if stage == "initial" {
			browser = upgradeAccount(t, api.URL, "browser", "riido-cli:", &calls)
			desktop = upgradeAccount(t, api.URL, "desktop", "riido-cli-desktop:", &calls)
		}
		browser(cli)
		desktop(cli)
		fmt.Println("verified-" + stage)
	}
}

func upgradeAccount(t *testing.T, resource, origin, prefix string, calls *atomic.Int32) func(string) {
	t.Helper()
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(prefix+resource)))
	slot := "access-" + key
	for _, kind := range []string{"access-", "grant-", "session-"} {
		if _, err := readWindowsSlot(kind + key); !errors.Is(err, ErrNotFound) {
			t.Fatal("expected unused loopback slots")
		}
	}
	grant := map[string]any{
		"session_id": "upgrade-" + origin, "access_token": "upgrade-" + origin, "token_type": "Bearer", "scope": "read", "expires_at": time.Now().UTC().Add(time.Hour),
		"binding": map[string]string{"resource": resource, "client_id": "riido-cli", "account_id": origin, "key_fingerprint": strings.Repeat("a", 64), "auth_origin": origin},
	}
	raw, err := json.Marshal(map[string]any{"schema_version": "riido-cli-access.v1", "grant": grant})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := windowsCachedAccess(request{Operation: "access-save", Key: key}, raw); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := setRegistryBinary(slot, nil); err != nil {
			t.Error(err)
		}
	})
	original, err := readWindowsSlot(slot)
	if err != nil || len(original) == 0 {
		t.Fatal("missing initial protected record")
	}
	return func(cli string) {
		t.Helper()
		before := calls.Load()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		output, err := exec.CommandContext(ctx, filepath.Clean(cli), "whoami", "--profile", "local", "--auth-origin", origin, "--no-input", "--json").Output()
		var result struct {
			Data struct{ Identity struct{ ID string } }
		}
		if err != nil || json.Unmarshal(output, &result) != nil || result.Data.Identity.ID != origin || calls.Load() != before+1 {
			t.Fatalf("%s: warm read failed (exit %v, requests %d)", origin, err, calls.Load()-before)
		}
		if current, err := readWindowsSlot(slot); err != nil || !bytes.Equal(current, original) {
			t.Fatalf("%s: protected record changed", origin)
		}
	}
}
