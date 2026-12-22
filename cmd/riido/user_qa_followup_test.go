package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestUserAuthFailureReasons(t *testing.T) {
	for err, want := range map[error]string{
		standalonecli.ErrWriteConsentRequired: "WRITE_CONSENT_REQUIRED", standalonecli.ErrWriteRefreshRequired: "WRITE_REFRESH_REQUIRED",
		userauth.ErrNotAuthenticated: "LOGIN_REQUIRED", userauth.ErrReauthRequired: "REAUTH_REQUIRED",
		userauth.ErrConfirmationCancelled: "DEVICE_CONFIRMATION_CANCELLED", userauth.ErrStoreLocked: "DEVICE_CONFIRMATION_REQUIRED",
	} {
		var args contextcli.Args
		args.NoInput = true
		e := userAuthErrorFor(args, err)
		env := contextcli.FailureEnvelope("req", e)
		if env.Error.Code != contextcli.CodeAuthRequired || e.ExitCode() != 3 || len(env.Warnings) != 1 || env.Warnings[0].Code != want {
			t.Errorf("%s: %+v", want, env)
		}
	}
}

func TestWorkBranchDefaultsToWorkspaceLocator(t *testing.T) {
	h := newContextHarness(t, nil)
	calls := 0
	service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var q struct {
			Query     string
			Variables map[string]any
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil || q.Variables["workspaceId"] != "workspace-one" {
			t.Error("lost workspace")
		}
		if strings.Contains(q.Query, "resolveCLIWorkReference") && strings.Contains(q.Query, "locatorVersion:2") {
			fmt.Fprint(w, `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","teamId":null,"id":"work-one","key":"","keyNumber":"","componentType":"project"}}}`)
			return
		}
		if q.Variables["version"] != float64(2) || q.Variables["componentId"] != "work-one" {
			t.Error("unexpected locator")
		}
		fmt.Fprint(w, `{"data":{"getComponentReadScope":{"rootId":"work-one","teamId":null,"workspaceId":"workspace-one","works":[{"id":"work-one","kind":"component","summary":{"id":"work-one","branchName":"test-branch"}}]}}}`)
	})
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
	err := runWork(h.io, []string{"branch", "work-one", "--workspace", "workspace-one"})
	if err != nil || calls != 2 || h.stdout.String() != "test-branch\n" {
		t.Fatalf("branch: %v, %d, %s", err, calls, h.stderr.String())
	}
}
