package workdir

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCodexResumeContractRequiresBoundOriginJournal(t *testing.T) {
	for _, mismatch := range []string{"", "TaskID", "RunID", "ProviderKind", "CapabilityFingerprint"} {
		t.Run(mismatch, func(t *testing.T) {
			root := t.TempDir()
			store := NewFSAdapter(root)
			record := nativeSessionFixture()
			record.Provider = "codex"
			record.RuntimeHint = NativeRuntimeHint{Executable: "/host/codex", Version: "codex-cli 0.172.0"}
			if err := store.PinNativeSession(record); err != nil {
				t.Fatal(err)
			}
			got, _, _ := store.LookupNativeSession("codex", record.SessionID)
			path := filepath.Join(filepath.Dir(got.Workdir), "ir", "events.jsonl")
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			event := map[string]string{"TaskID": record.TaskID, "RunID": record.OriginRunID, "ProviderKind": "codex", "CapabilityFingerprint": record.Fingerprint, "RuntimeID": "runtime", "PolicyBundleVersion": "policy", "ProtocolKind": "codex-app-server", "AdapterID": "codex", "AdapterVersion": "adapter-v1", "ProtocolVersion": "v1", "ProviderVersion": "codex-cli 0.172.0"}
			if mismatch != "" {
				event[mismatch] = "foreign"
			}
			body, _ := json.Marshal(event)
			if err := os.WriteFile(path, body, 0o600); err != nil {
				t.Fatal(err)
			}
			got, _, err := NewFSAdapter(root).LookupNativeSession("codex", record.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			if (got.RuntimeHint.Contract.RuntimeID != "") != (mismatch == "") {
				t.Fatalf("contract accepted with mismatch %q: %+v", mismatch, got.RuntimeHint)
			}
		})
	}
}
