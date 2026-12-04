package supervisor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/bridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/controlplane"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
	"github.com/teamswyg/riido-daemon/internal/execution"
	"github.com/teamswyg/riido-daemon/internal/workdir"
)

const metadataSessionOriginRun = "native_session_origin_run"

var errNativeSessionBinding = errors.New("native session continuity could not be verified")

func (a *Actor) nativeSessionRecord(req *bridge.TaskRequest, capView runtimeactor.Capability, sessionID string) (workdir.NativeSession, error) {
	ids, err := workspacePrepareIDs(req)
	if err != nil {
		return workdir.NativeSession{}, err
	}
	binding := a.nativeSessionExecutionBinding(req)
	data, err := json.Marshal(struct {
		Worktree any
		Binding  *execution.Binding
	}{req.Worktree, binding})
	if err != nil {
		return workdir.NativeSession{}, err
	}
	hash := sha256.Sum256(data)
	origin := firstMetadata(req.Metadata, metadataSessionOriginRun)
	if origin == "" {
		origin = ids.runID
	}
	return workdir.NativeSession{
		Schema: 1, Provider: string(req.Provider), SessionID: sessionID,
		WorkspaceID: ids.workspaceID, TaskID: ids.logicalTaskID,
		AgentID: req.Metadata[controlplane.MetadataAgentID], Fingerprint: capView.CapabilityFingerprint,
		GrantHash: hex.EncodeToString(hash[:]), OriginRunID: origin, CheckoutUnavailable: req.AssignmentCheckoutUnavailable,
	}, nil
}

func (a *Actor) restoreNativeSessionWorkspace(req *bridge.TaskRequest, runtimeID string, capView runtimeactor.Capability, ws *workdir.Workspace) (bool, error) {
	delete(req.Metadata, metadataSessionOriginRun)
	if req.ResumeSessionID == "" {
		return false, nil
	}
	if !capView.SupportsResume {
		return false, fmt.Errorf("%w: provider does not support native resume", errNativeSessionBinding)
	}
	store, ok := a.cfg.Workdir.(workdir.NativeSessions)
	if !ok {
		return false, nil
	}
	record, found, err := store.LookupNativeSession(string(req.Provider), req.ResumeSessionID)
	if err != nil {
		return false, fmt.Errorf("%w: invalid local binding", errNativeSessionBinding)
	}
	if !found {
		// Compatibility for sessions made before this index existed. Never
		// claim that their local cwd/history ownership has been verified.
		_, idErr := workspacePrepareIDs(req)
		if idErr != nil {
			return false, idErr
		}
		if req.Worktree != nil || a.nativeSessionExecutionBinding(req) != nil {
			return false, fmt.Errorf("%w: repository resume has no local binding", errNativeSessionBinding)
		}
		a.forwardReportEvent(taskEventMsg{taskID: req.ID, event: agentbridge.Event{
			Kind: agentbridge.EventWarning,
			Text: "Native session has no local workspace binding; using legacy workspace selection",
		}})
		return false, nil
	}
	want, err := a.nativeSessionRecord(req, capView, req.ResumeSessionID)
	if err != nil {
		return false, err
	}
	want.OriginRunID = record.OriginRunID
	want.CheckoutUnavailable = record.CheckoutUnavailable
	if a.compatibleCodexResume(record, runtimeID, capView) {
		want.Fingerprint = record.Fingerprint
	}
	cwd := record.Workdir
	record.Workdir = ""
	record.RuntimeHint = workdir.NativeRuntimeHint{}
	if want != record || !capView.SupportsResume {
		return false, fmt.Errorf("%w: task, agent, runtime or repository grant changed", errNativeSessionBinding)
	}
	// Derive the original cwd from identity, not a path supplied by the
	// provider. Resolve symlinks and reject deleted/out-of-root history.
	canonical, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return false, fmt.Errorf("%w: retained working directory is missing", errNativeSessionBinding)
	}
	runs, err := filepath.EvalSymlinks(filepath.Dir(filepath.Dir(cwd)))
	if err != nil {
		return false, err
	}
	rel, err := filepath.Rel(runs, canonical)
	info, statErr := os.Stat(canonical)
	if err != nil || !filepath.IsLocal(rel) || canonical != filepath.Join(runs, record.OriginRunID, "workdir") || statErr != nil || !info.IsDir() {
		return false, fmt.Errorf("%w: retained working directory is invalid", errNativeSessionBinding)
	}
	if cloneURL, cloneErr := assignmentCloneURL(req.Worktree); cloneErr != nil {
		return false, cloneErr
	} else if cloneURL != "" && !record.CheckoutUnavailable {
		gitInfo, gitErr := os.Stat(filepath.Join(cwd, ".git"))
		if gitErr != nil || !gitInfo.IsDir() {
			return false, fmt.Errorf("%w: retained assignment repository is missing", errNativeSessionBinding)
		}
	}
	req.AssignmentCheckoutUnavailable = record.CheckoutUnavailable
	ws.Workdir = cwd
	req.Metadata[metadataSessionOriginRun] = record.OriginRunID
	return true, nil
}

func (a *Actor) pinTaskNativeSession(task *runningTask, ev agentbridge.Event) error {
	store, ok := a.cfg.Workdir.(workdir.NativeSessions)
	if !ok || task.request == nil || task.events == nil || !task.events.capability.SupportsResume || ev.Kind != agentbridge.EventSessionIdentified || ev.SessionID == "" {
		return nil
	}
	record, err := a.nativeSessionRecord(task.request, task.events.capability, ev.SessionID)
	if err == nil {
		// Keep ownership immutable after a proven runtime upgrade. Subsequent
		// follow-ups recompute compatibility rather than trusting a persisted bypass.
		if task.request.ResumeSessionID == ev.SessionID {
			previous, found, lookupErr := store.LookupNativeSession(string(task.request.Provider), ev.SessionID)
			if lookupErr != nil {
				return fmt.Errorf("%w: invalid local binding", errNativeSessionBinding)
			}
			if found && a.compatibleCodexResume(previous, task.events.runtimeID, task.events.capability) {
				record.Fingerprint = previous.Fingerprint
			}
		}
		record.RuntimeHint = workdir.NativeRuntimeHint{Executable: task.events.capability.Executable, Version: task.events.capability.Version}
		err = store.PinNativeSession(record)
	}
	if err != nil {
		return fmt.Errorf("%w: could not persist provider session ownership", errNativeSessionBinding)
	}
	task.nativeSessionID = ev.SessionID
	return nil
}

func (a *Actor) nativeSessionExecutionBinding(req *bridge.TaskRequest) *execution.Binding {
	if req.HostExecutionBindingSelected {
		return req.HostExecutionBinding
	}
	ids, err := workspacePrepareIDs(req)
	if err != nil {
		return nil
	}
	bindings := a.cfg.ExecutionBindings
	if a.cfg.ExecutionBindingStore != nil {
		bindings = a.cfg.ExecutionBindingStore.Snapshot()
	}
	for _, candidate := range bindings {
		if candidate.WorkspaceID == ids.workspaceID && candidate.TaskID == ids.logicalTaskID {
			return &candidate
		}
	}
	return nil
}
