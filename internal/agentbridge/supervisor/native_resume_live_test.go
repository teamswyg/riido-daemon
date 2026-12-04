package supervisor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
	"github.com/teamswyg/riido-daemon/internal/process/processexec"
)

func TestIntegrationCodexUpgradeNativeConversation(t *testing.T) {
	old, next := os.Getenv("RIIDO_CODEX_UPGRADE_FROM"), os.Getenv("RIIDO_CODEX_UPGRADE_TO")
	if old == "" || next == "" {
		t.Skip("set RIIDO_CODEX_UPGRADE_FROM and RIIDO_CODEX_UPGRADE_TO to verified CLI paths")
	}
	root, home := t.TempDir(), nativeUpgradeHome(t)
	var sessionID, originalCwd, originalFingerprint string
	for i, exe := range []string{old, next, next} {
		a, _ := historyActor(root)
		rt, err := runtimeactor.New(runtimeactor.Config{RuntimeID: "runtime", Adapters: []agentbridge.Adapter{&nativeUpgradeAdapter{executable: exe, home: home}}, Process: processexec.New(), PolicyBundleVersion: a.cfg.PolicyBundleVersion, HardTimeout: 20 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		if err = rt.Start(ctx); err != nil {
			cancel()
			t.Fatal(err)
		}
		status, err := rt.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		req := historyRequest(fmt.Sprintf("run-%d", i), sessionID)
		req.Provider = "codex"
		req.Prompt = "Return fixture"
		req.Model = "gpt-5"
		req.AllowExperimentalRuntime = true
		selected, err := a.selectNativeResume(ctx, rt, &status, req)
		if err != nil || selected != nil {
			t.Fatalf("current admission: %v", err)
		}
		prepared, err := a.prepareWorkspace(ctx, status, req)
		if err != nil {
			t.Fatal(err)
		}
		req.Cwd = prepared.workspace.Workdir
		capView := status.Capabilities[0]
		if i == 0 {
			originalCwd = req.Cwd
			originalFingerprint = capView.CapabilityFingerprint
			if err = os.WriteFile(filepath.Join(originalCwd, "marker"), []byte("retained"), 0o600); err != nil {
				t.Fatal(err)
			}
		} else {
			if req.Cwd != originalCwd || capView.CapabilityFingerprint == originalFingerprint {
				t.Fatal("cwd or current fingerprint lost")
			}
			req.ExpectedCapabilityFingerprint = originalFingerprint
			if _, err = rt.Submit(ctx, *req); !errors.Is(err, runtimeactor.ErrRuntimePinViolated) {
				t.Fatalf("stale live pin accepted: %v", err)
			}
		}
		req.ExpectedCapabilityFingerprint = capView.CapabilityFingerprint
		h, err := rt.Submit(ctx, *req)
		if err != nil {
			t.Fatal(err)
		}
		task := &runningTask{request: req, workspace: prepared.workspace, events: prepared.events}
		for ev := range h.Events() {
			if ev.Kind == agentbridge.EventSessionIdentified {
				if sessionID != "" && ev.SessionID != sessionID {
					t.Fatal("native ID changed")
				}
				if err = a.pinTaskNativeSession(task, ev); err != nil {
					t.Fatal(err)
				}
				sessionID = ev.SessionID
			}
		}
		result := <-h.Result()
		if result.Status != agentbridge.ResultCompleted || result.Output != "native upgrade fixture" || sessionID == "" {
			t.Fatalf("native result: %+v", result)
		}
		if b, err := os.ReadFile(filepath.Join(originalCwd, "marker")); err != nil || string(b) != "retained" {
			t.Fatal("native work lost")
		}
		t.Logf("turn=%d version=%s same_native_id=%s same_cwd=true live_pin_checked=%v", i, capView.Version, sessionID, i > 0)
		stopCtx, stop := context.WithTimeout(context.Background(), time.Second)
		_ = rt.Stop(stopCtx)
		stop()
		cancel()
	}
}
