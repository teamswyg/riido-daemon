package securecredential

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Run only from the disposable standard-account fixture. Every phase is a
// separate logon of the same Windows user. Nothing is seeded after "first".
func TestStandardWindowsUpgrade(t *testing.T) {
	phase := os.Getenv("RIIDO_TEST_UPGRADE_PHASE")
	if phase == "" {
		t.Skip("requires the standard-account fixture")
	}
	stage := "user"
	defer func() {
		if t.Failed() {
			t.Log("upgrade-failure", stage)
		}
	}()
	current, err := user.Current()
	if err != nil || current.Uid != os.Getenv("RIIDO_TEST_STANDARD_SID") || !regexp.MustCompile("^riido[0-9a-f]{14}$").MatchString(filepath.Base(current.Username)) {
		t.Fatal("expected the temporary standard account")
	}
	if phase != "first" && phase != "isolated" && phase != "upgrade" && phase != "rollback" {
		t.Fatal("unknown installation phase")
	}
	stage = "image"
	probe, err := os.Executable()
	cli := filepath.Join(filepath.Dir(probe), "riido.exe")
	if err != nil || installedWindowsImage(cli, "riido.exe") != nil {
		t.Fatal("not the registered CLI")
	}
	stage = "origin"
	const address = "127.0.0.1:36472"
	const resource = "http://" + address
	if os.Getenv("RIIDO_CLI_API_URL") != resource {
		t.Fatal("requires the local fixture")
	}
	stage = "listen"
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		t.Fatal("cannot reserve the isolated API origin")
	}
	var calls atomic.Int32
	var edit atomic.Pointer[standardTitleEdit]
	var outage atomic.Bool
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if phase == "isolated" {
			calls.Add(1)
			t.Error("unexpected request from the second profile")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if scenario := edit.Load(); scenario != nil {
			scenario.serve(t, w, r)
			return
		}
		calls.Add(1)
		var body struct {
			Query     string
			Variables struct{ ComponentID, TeamID string }
		}
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" || json.NewDecoder(r.Body).Decode(&body) != nil || strings.Contains(body.Query, "mutation") {
			t.Error("only synthetic reads are allowed")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var id string
		switch r.Header.Get("Authorization") {
		case "Bearer " + standardReadToken("browser"):
			id = "browser"
		case "Bearer " + standardReadToken("desktop"):
			id = "desktop"
		default:
			t.Error("unexpected synthetic access grant")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if phase == "upgrade" && !outage.Load() && strings.Contains(body.Query, "getComponent(") && body.Variables.ComponentID == "task-one" && body.Variables.TeamID == "team-one" {
			_, _ = fmt.Fprintf(w, `{"data":{"getComponent":{"id":"task-one","workspaceId":"workspace-one","componentType":"task","title":"기존 작업 %s","componentMembers":[],"componentLabels":[]}}}`, id)
			return
		}
		if !strings.Contains(body.Query, "getMyAccountInfo") {
			t.Error("unexpected read")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if outage.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = fmt.Fprintf(w, `{"data":{"getMyAccountInfo":{"id":"%s","username":"Fixture","email":"fixture@example.test"}}}`, id)
	})}
	go func() {
		if e := server.Serve(listener); !errors.Is(e, http.ErrServerClosed) {
			t.Error("fixture server stopped unexpectedly")
		}
	}()
	defer server.Close()
	for _, origin := range []string{"browser", "desktop"} {
		stage = "slots"
		prefix := "riido-cli:"
		if origin == "desktop" {
			prefix = "riido-cli-desktop:"
		}
		key := fmt.Sprintf("%x", sha256.Sum256([]byte(prefix+resource)))
		if phase == "isolated" {
			stage = "isolation"
			verifyStandardIsolation(t, cli, origin, key, standardWriteKey(t, resource, origin))
			continue
		}
		for _, name := range []string{"grant-", "session-"} {
			if _, e := readWindowsSlot(name + key); !errors.Is(e, ErrNotFound) {
				t.Fatal("expected no protected login or renewal")
			}
		}
		if phase == "first" {
			if _, e := readWindowsSlot("access-" + key); !errors.Is(e, ErrNotFound) {
				t.Fatal("expected an empty fixture slot")
			}
			stage = "seed"
			grant := map[string]any{
				"session_id": "session-" + origin, "access_token": standardReadToken(origin), "token_type": "Bearer", "scope": "read", "expires_at": time.Now().UTC().Add(time.Hour),
				"binding": map[string]string{"resource": resource, "client_id": "riido-cli", "account_id": origin, "key_fingerprint": strings.Repeat("a", 64), "auth_origin": origin},
			}
			raw, e := json.Marshal(map[string]any{"schema_version": "riido-cli-access.v1", "grant": grant})
			if e != nil {
				t.Fatal(e)
			}
			if _, e = windowsCachedAccess(request{Key: key, Operation: "access-save"}, raw); e != nil {
				t.Fatal("cannot seed the synthetic grant")
			}
		}
		if phase == "upgrade" {
			stage = "outage"
			outage.Store(true)
			verifyWindowsAccessDuringOutage(t, cli, origin, key, &calls)
			outage.Store(false)
		}
		stage = "request"
		before := calls.Load()
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		output, e := exec.CommandContext(ctx, cli, "whoami", "--profile", "local", "--auth-origin", origin, "--no-input", "--json").Output()
		cancel()
		var result struct {
			Data  struct{ Identity struct{ ID string } }
			Error struct{ Code string }
		}
		if json.Unmarshal(output, &result) != nil {
			t.Fatal("missing identity response")
		}
		if e != nil || result.Data.Identity.ID != origin || calls.Load() != before+1 {
			stage = origin + "-response"
			if calls.Load() == before {
				stage = origin + "-offline"
				switch result.Error.Code {
				case "AUTH_REQUIRED":
					stage = origin + "-auth"
				case "UNAVAILABLE":
					stage = origin + "-unavailable"
				}
			}
			t.Fatalf("%s: %s identity was not preserved", phase, origin)
		}
		if phase == "upgrade" {
			stage = "work"
			verifyWindowsTaskRead(t, cli, origin, &calls)
		}
		stage = "save"
		login, err := readWindowsSlot("access-" + key)
		if err != nil || len(login) == 0 {
			t.Fatal("missing original login before title checks")
		}
		verifyStandardTitleEdit(t, cli, resource, origin, phase, &edit)
		if current, err := readWindowsSlot("access-" + key); err != nil || !bytes.Equal(current, login) {
			t.Fatal("title checks disturbed original login")
		}
		stage = "cleanup"
		if phase == "rollback" {
			if _, e = windowsCachedAccess(request{Key: key, Operation: "access-delete"}, nil); e != nil {
				t.Fatal("cannot remove synthetic access")
			}
			if _, e = readWindowsSlot("access-" + key); !errors.Is(e, ErrNotFound) {
				t.Fatal("synthetic access not removed")
			}
		}
	}
	expected := int32(2)
	if phase == "isolated" {
		expected = 0
	}
	if phase == "upgrade" {
		expected += 6
	}
	if calls.Load() != expected {
		t.Fatal("unexpected requests")
	}
}

// The next normal read must use the same cached identity in a new process.
// Neither the fixture nor the CLI should replace credentials on a gateway error.
func verifyWindowsAccessDuringOutage(t *testing.T, cli, origin, key string, calls *atomic.Int32) {
	t.Helper()
	slot := "access-" + key
	initial, err := readWindowsSlot(slot)
	if err != nil || len(initial) == 0 {
		t.Fatal("expected a warm protected access record")
	}
	before := calls.Load()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, filepath.Clean(cli), "whoami", "--profile", "local", "--auth-origin", origin, "--no-input", "--json").Output()
	var result struct {
		Error struct{ Code string }
		Data  struct{ Identity struct{ ID string } }
	}
	if err == nil || ctx.Err() != nil || json.Unmarshal(output, &result) != nil || result.Error.Code != "UNAVAILABLE" || result.Data.Identity.ID != "" || calls.Load() != before+2 {
		t.Fatal("expected one retry and temporary unavailability without an identity")
	}
	if current, e := readWindowsSlot(slot); e != nil || !bytes.Equal(current, initial) {
		t.Fatal("temporary outage disturbed the protected record")
	}
}

func verifyWindowsTaskRead(t *testing.T, cli, origin string, calls *atomic.Int32) {
	t.Helper()
	before := calls.Load()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, filepath.Clean(cli), "work", "get", "task-one", "--team-id", "team-one", "--profile", "local", "--auth-origin", origin, "--no-input", "--json").Output()
	var result struct {
		Data struct{ Work struct{ ID, Title string } }
	}
	if err != nil || json.Unmarshal(out, &result) != nil || result.Data.Work.ID != "task-one" || result.Data.Work.Title != "기존 작업 "+origin || calls.Load() != before+1 {
		t.Fatalf("unexpected %s work read after upgrade", origin)
	}
}

// Only inspect the current disposable user's HKCU. The original user already
// has both grants for these selectors and exercises them again after this phase.
func verifyStandardIsolation(t *testing.T, cli, origin, login, workspace string) {
	t.Helper()
	assertEmpty := func() {
		t.Helper()
		for _, key := range []string{login, workspace} {
			for _, prefix := range []string{"grant-", "session-", "access-"} {
				if _, err := readWindowsSlot(prefix + key); !errors.Is(err, ErrNotFound) {
					t.Fatal("unexpected credential in the second profile")
				}
			}
		}
	}
	assertEmpty()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for _, args := range [][]string{
		{"whoami"},
		{"work", "update", "RD-22", "--workspace", "workspace-one", "--team-id", "team-one", "--title", "저장 차단", "--idempotency-key", "isolated-" + origin, "--return-component-data", "false"},
	} {
		args = append(args, "--profile", "local", "--auth-origin", origin, "--no-input", "--json")
		out, err := exec.CommandContext(ctx, filepath.Clean(cli), args...).Output()
		var exit *exec.ExitError
		var result struct {
			Data  *struct{}
			Error struct{ Code string }
		}
		if ctx.Err() != nil || !errors.As(err, &exit) || exit.ExitCode() != 3 || json.Unmarshal(out, &result) != nil ||
			result.Error.Code != "AUTH_REQUIRED" || result.Data != nil {
			t.Fatal("expected authentication refusal without account or task data")
		}
		assertEmpty()
	}
}
