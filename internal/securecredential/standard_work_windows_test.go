package securecredential

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const standardTaskRevision = "2026-12-03T10:11:12.123456Z"

// Only the local test server understands these values. The middle segment
// lets the CLI locate the workspace slot belonging to this read session.
func standardReadToken(origin string) string {
	claims := []byte(`{"cliGrantId":"parent-` + origin + `"}`)
	return "fixture." + base64.RawURLEncoding.EncodeToString(claims) + ".fixture"
}

type standardTitleEdit struct {
	origin  string
	allowed bool
	calls   atomic.Int32
	saved   atomic.Pointer[string]
}

func (s *standardTitleEdit) serve(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	var body struct {
		Query     string
		Variables struct {
			WorkspaceID, TeamID, Reference, ComponentID string
			Input                                       map[string]string
		}
	}
	if r.Method != http.MethodPost || r.URL.RequestURI() != "/graphql" || json.NewDecoder(r.Body).Decode(&body) != nil {
		t.Error("unexpected title request")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	v := body.Variables
	n := s.calls.Add(1)
	bearer := r.Header.Get("Authorization")
	read := bearer == "Bearer "+standardReadToken(s.origin) && !strings.Contains(body.Query, "mutation")
	w.Header().Set("Content-Type", "application/json")
	switch {
	case n == 1 && read && strings.Contains(body.Query, "getMyAccountInfo"):
		_, _ = fmt.Fprintf(w, `{"data":{"getMyAccountInfo":{"id":%q}}}`, s.origin)
		return
	case n == 2 && read && strings.Contains(body.Query, "resolveCLIWorkReference(") && v.Reference == "RD-22" && v.WorkspaceID == "workspace-one" && v.TeamID == "team-one":
		_, _ = fmt.Fprintf(w, `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","teamId":"team-one","id":"task-one","key":"RD-22","keyNumber":"22","componentType":"task","isTemplate":false,"updatedAt":%q}}}`, standardTaskRevision)
		return
	case n == 3 && s.allowed && bearer == "Bearer fixture-write-"+s.origin && body.Query == "mutation CLIWorkChange($input:CLIWorkChangeInput!){applyCLIWorkChange(input:$input)}":
		in := v.Input
		title := in["title"]
		if len(in) == 9 && in["action"] == "UPDATE" && in["workspaceId"] == "workspace-one" && in["teamId"] == "team-one" &&
			in["componentId"] == "task-one" && in["expectedUserId"] == s.origin && in["parentGrantId"] == "parent-"+s.origin &&
			in["expectedUpdatedAt"] == standardTaskRevision && in["idempotencyKey"] == "title-"+s.origin &&
			title == "저장 확인 "+s.origin && s.saved.CompareAndSwap(nil, &title) {
			_, _ = fmt.Fprint(w, `{"data":{"applyCLIWorkChange":"task-one"}}`)
			return
		}
	case n == 4 && read && s.saved.Load() != nil && strings.Contains(body.Query, "getComponent(") && v.ComponentID == "task-one" && v.TeamID == "team-one":
		_, _ = fmt.Fprintf(w, `{"data":{"getComponent":{"id":"task-one","workspaceId":"workspace-one","componentType":"task","title":%q,"componentMembers":[],"componentLabels":[]}}}`, *s.saved.Load())
		return
	}
	t.Error("unexpected title operation, grant or revision")
	w.WriteHeader(http.StatusForbidden)
}

func verifyStandardTitleEdit(t *testing.T, cli, resource, origin, phase string, active *atomic.Pointer[standardTitleEdit]) {
	t.Helper()
	identity, err := json.Marshal([]string{"riido-cli-workspace-write.v1", resource, origin, "workspace-one", "parent-" + origin, "work:write"})
	if err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("%x", sha256.Sum256(identity))
	slot := "grant-" + key
	// Status only checks existence. Never create a usable primary credential
	// or invoke Windows Hello in the unattended standard-account fixture.
	marker := []byte("test-only-presence-" + origin)
	current, err := readWindowsSlot(slot)
	access, accessErr := readWindowsSlot("access-" + key)
	if phase == "first" {
		if !errors.Is(err, ErrNotFound) || !errors.Is(accessErr, ErrNotFound) {
			t.Fatal("expected empty write slots")
		}
	} else if err != nil || !bytes.Equal(current, marker) || accessErr != nil || len(access) == 0 {
		t.Fatal("workspace fixture lost across installation")
	}
	if phase == "rollback" && setRegistryBinary(slot, nil) != nil {
		t.Fatal("cannot remove presence marker")
	}
	edit := &standardTitleEdit{origin: origin, allowed: phase == "upgrade"}
	active.Store(edit)
	defer active.Store(nil)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	title := "저장 확인 " + origin
	run := func(args ...string) ([]byte, error) {
		args = append(args, "--team-id", "team-one", "--profile", "local", "--auth-origin", origin, "--no-input", "--json")
		return exec.CommandContext(ctx, filepath.Clean(cli), args...).Output()
	}
	out, err := run("work", "update", "RD-22", "--workspace", "workspace-one", "--title", title, "--idempotency-key", "title-"+origin, "--return-component-data", "false")
	var result struct {
		Data struct {
			WorkID, IdempotencyKey string
			Atomic                 bool
		}
		Error    struct{ Code string }
		Warnings []struct{ Code string }
	}
	if ctx.Err() != nil || json.Unmarshal(out, &result) != nil {
		t.Fatal("no title response")
	}
	if edit.allowed {
		if err != nil || result.Data.WorkID != "task-one" || !result.Data.Atomic || result.Data.IdempotencyKey != "title-"+origin || edit.calls.Load() != 3 || edit.saved.Load() == nil {
			t.Fatal("expected one confirmed title change")
		}
		out, err = run("work", "get", "task-one")
		var data struct {
			Data struct{ Work struct{ ID, Title string } }
		}
		if err != nil || json.Unmarshal(out, &data) != nil || data.Data.Work.ID != "task-one" || data.Data.Work.Title != title || edit.calls.Load() != 4 {
			t.Fatal("saved title not visible in fresh process")
		}
		return
	}
	if err == nil || result.Error.Code != "AUTH_REQUIRED" || len(result.Warnings) != 1 || result.Warnings[0].Code != "WRITE_CONSENT_REQUIRED" || edit.calls.Load() != 2 || edit.saved.Load() != nil {
		t.Fatal("expected consent denial before mutation")
	}
	if phase == "first" {
		// Workspace write slots use browser consent for both read origins.
		grant := map[string]any{
			"session_id": "write-" + origin, "access_token": "fixture-write-" + origin, "token_type": "Bearer", "scope": "work:write", "expires_at": time.Now().UTC().Add(time.Hour),
			"binding": map[string]string{"resource": resource, "client_id": "riido-cli", "account_id": origin, "key_fingerprint": strings.Repeat("a", 64), "auth_origin": "browser"},
		}
		raw, e := json.Marshal(map[string]any{"schema_version": "riido-cli-access.v1", "grant": grant})
		if e != nil || setRegistryBinary(slot, marker) != nil {
			t.Fatal("cannot prepare synthetic write grant")
		}
		if _, e = windowsCachedAccess(request{Key: key, Operation: "access-save"}, raw); e != nil {
			t.Fatal("cannot cache synthetic write grant")
		}
		return
	}
	if _, err = windowsCachedAccess(request{Key: key, Operation: "access-delete"}, nil); err != nil {
		t.Fatal("cannot remove synthetic write grant")
	}
	for _, name := range []string{slot, "access-" + key} {
		if _, e := readWindowsSlot(name); !errors.Is(e, ErrNotFound) {
			t.Fatal("write fixture not removed")
		}
	}
}
