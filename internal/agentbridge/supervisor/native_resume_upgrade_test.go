package supervisor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
	"github.com/teamswyg/riido-daemon/internal/execution"
	"github.com/teamswyg/riido-daemon/internal/workdir"
)

func upgradeHistory(t *testing.T, root string) (*Actor, runtimeactor.Status) {
	t.Helper()
	a, s := historyActor(root)
	c := &s.Capabilities[0]
	c.Provider, c.Version, c.Executable = "codex", "codex-cli 0.172.0", filepath.Join(root, "removed-codex")
	c.ProtocolKind, c.AdapterID, c.AdapterVersion, c.ProtocolVersion = "codex-app-server", "codex", "riido-agentbridge-adapter.v1", "v1"
	c.CompatibilityStatus = "compatible"
	return a, s
}

func TestCodexUpgradeRetainsWorkspaceAndBindingAcrossRestart(t *testing.T) {
	root := t.TempDir()
	a, s := upgradeHistory(t, root)
	req := historyRequest("first", "")
	req.Provider = "codex"
	first := prepareAndPinHistory(t, a, s, req)
	marker := filepath.Join(first.workspace.Workdir, "retained.txt")
	if err := os.WriteFile(marker, []byte("original work"), 0o600); err != nil {
		t.Fatal(err)
	}
	original, _, _ := a.cfg.Workdir.(workdir.NativeSessions).LookupNativeSession("codex", "session")
	for _, run := range []string{"second", "third"} {
		a, s = upgradeHistory(t, root)
		s.Capabilities[0].Version, s.Capabilities[0].CapabilityFingerprint = "codex-cli 0.174.0", "upgraded-pin"
		req = historyRequest(run, "session")
		req.Provider = "codex"
		// No old executable exists. A compatible current selection must not search it.
		selected, err := a.selectNativeResume(context.Background(), &runtimeactor.Actor{}, &s, req)
		if err != nil || selected != nil {
			t.Fatalf("upgrade admission: %v", err)
		}
		next := prepareAndPinHistory(t, a, s, req)
		if next.workspace.Workdir != first.workspace.Workdir {
			t.Fatal("lost native cwd")
		}
		if next.events.capability.CapabilityFingerprint != "upgraded-pin" {
			t.Fatal("execution uses stale pin")
		}
		got, _, err := a.cfg.Workdir.(workdir.NativeSessions).LookupNativeSession("codex", "session")
		if err != nil || got.Fingerprint != original.Fingerprint || got.OriginRunID != original.OriginRunID {
			t.Fatalf("binding rewritten: %+v %v", got, err)
		}
		if data, err := os.ReadFile(marker); err != nil || string(data) != "original work" {
			t.Fatal("work lost")
		}
	}
}

func TestCodexUpgradeRejectsScopeAndContractChanges(t *testing.T) {
	for _, change := range []string{"task", "agent", "workspace", "grant", "runtime", "policy", "adapter", "protocol", "major", "older", "same-version", "prerelease", "unavailable", "resume", "missing-journal", "foreign-journal"} {
		t.Run(change, func(t *testing.T) {
			a, s := upgradeHistory(t, t.TempDir())
			req := historyRequest("first", "")
			req.Provider = "codex"
			first := prepareAndPinHistory(t, a, s, req)
			req = historyRequest("next", "session")
			req.Provider = "codex"
			c := &s.Capabilities[0]
			c.Version, c.CapabilityFingerprint = "codex-cli 0.174.0", "upgraded-pin"
			switch change {
			case "task", "agent", "workspace":
				req.Metadata[change+"_id"] = "other"
			case "grant":
				a.cfg.ExecutionBindings = []execution.Binding{{WorkspaceID: "workspace", TaskID: "task", Repository: "/other/repo"}}
			case "runtime":
				s.RuntimeID = "other"
			case "policy":
				a.cfg.PolicyBundleVersion = "other"
			case "adapter":
				c.AdapterVersion = "other"
			case "protocol":
				c.ProtocolVersion = "other"
			case "major":
				c.Version = "codex-cli 1.0.0"
			case "older":
				c.Version = "codex-cli 0.171.0"
			case "same-version":
				c.Version = "codex-cli 0.172.0"
			case "prerelease":
				c.Version = "codex-cli 0.174.0-beta"
			case "unavailable":
				c.Available = false
			case "resume":
				c.SupportsResume = false
			case "missing-journal":
				if err := os.Remove(filepath.Join(first.workspace.IR, "events.jsonl")); err != nil {
					t.Fatal(err)
				}
			case "foreign-journal":
				if err := os.WriteFile(filepath.Join(first.workspace.IR, "events.jsonl"), []byte(`{"CapabilityFingerprint":"foreign"}`), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := a.prepareWorkspace(context.Background(), s, req); !errors.Is(err, errNativeSessionBinding) {
				t.Fatalf("accepted %s: %v", change, err)
			}
		})
	}
}
