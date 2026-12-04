package workdir

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
)

// Executable hints only locate candidates. Compatibility evidence comes exclusively
// from the origin journal bound to the immutable session fingerprint.
func (a *FSAdapter) codexRuntimeHint(record NativeSession) NativeRuntimeHint {
	root, err := os.OpenRoot(a.root)
	if err != nil {
		return NativeRuntimeHint{}
	}
	defer root.Close()
	var hint NativeRuntimeHint
	readRuntimeHeader(root, nativeSessionPath(record.Provider, record.SessionID)+".runtime", &hint)
	// Pre-hint bindings already have the detected CLI version in the first IR event.
	path, err := filepath.Rel(a.root, filepath.Join(filepath.Dir(record.Workdir), "ir", "events.jsonl"))
	if err != nil {
		return hint
	}
	var event struct {
		NativeRuntimeContract
		CapabilityFingerprint, TaskID, RunID, ProviderKind string
	}
	if readRuntimeHeader(root, path, &event) && event.CapabilityFingerprint == record.Fingerprint {
		if hint.Version == "" {
			hint.Version = event.ProviderVersion
		}
		if event.TaskID == record.TaskID && event.RunID == record.OriginRunID && event.ProviderKind == record.Provider {
			hint.Contract = event.NativeRuntimeContract
		}
	}
	return hint
}

func readRuntimeHeader(root *os.Root, path string, value any) bool {
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	file, err := root.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	return json.NewDecoder(io.LimitReader(file, 16384)).Decode(value) == nil
}
