package main

import (
	"errors"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

const diagnosticsEnv = "RIIDO_CLI_DIAGNOSTICS_DIR"

var (
	usageIDPattern      = regexp.MustCompile(`^cli_[a-f0-9]{16}$`)
	usageVersionPattern = regexp.MustCompile(`^(dev|stage-[0-9a-f]{8}|v?[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}(-[a-z]+[.0-9]*)?)$`)
	observedUsage       atomic.Pointer[usageObservation]
)

// A CLI process handles one invocation. Observe only typed signals,
// never the raw options, which may contain credentials or document text.
type usageObservation struct {
	protected atomic.Bool
	handoffs  standalonecli.ApprovalUsage
	requestID atomic.Pointer[string]
	dryRun    atomic.Bool
}

type usageGroup struct {
	Invocation string          `json:"invocation,omitempty"`
	Command    string          `json:"command"`
	Version    string          `json:"version"`
	OS         string          `json:"os"`
	Mode       contextcli.Mode `json:"mode"`
}

type usageEvent struct {
	usageGroup
	ApprovalTracking bool   `json:"approval_tracking,omitempty"`
	ProtectedRequest bool   `json:"protected_request,omitempty"`
	BrowserHandoffs  uint32 `json:"browser_handoffs,omitempty"`
	DesktopHandoffs  uint32 `json:"desktop_handoffs,omitempty"`
	DecisionHandoffs uint32 `json:"decision_handoffs,omitempty"`
	RequestID        string `json:"request_id,omitempty"`
	Exit             int    `json:"exit"`
	Millis           int64  `json:"duration_ms"`
	AccessReused     bool   `json:"access_reused,omitempty"`
	ApprovalReused   bool   `json:"approval_reused,omitempty"`
	NewApproval      bool   `json:"new_approval,omitempty"`
	Refreshed        bool   `json:"refreshed,omitempty"`
	Login            bool   `json:"login,omitempty"`
	Reauthenticated  bool   `json:"reauthenticated,omitempty"`
}

// Return a static catalog path, never command-line values or unknown commands.
func observedCommand(args []string) string {
	var name string
	for _, cmd := range completionCatalog() {
		parts := strings.Fields(cmd.Path)
		if len(parts) <= len(args) && slices.Equal(parts, args[:len(parts)]) && len(cmd.Path) > len(name) {
			name = cmd.Path
		}
	}
	return name
}

func recordUsageRequest(id string) {
	if obs := observedUsage.Load(); obs != nil && usageIDPattern.MatchString(id) {
		obs.requestID.Store(&id)
	}
}

func recordUsagePreview(args contextcli.Args) {
	if obs := observedUsage.Load(); obs != nil && args.Bool("--dry-run") {
		obs.dryRun.Store(true)
	}
}

func runWithUsage(args []string) error {
	dir := os.Getenv(diagnosticsEnv)
	if dir == "" || (len(args) > 0 && args[0] == "doctor" && slices.Contains(args, "--usage")) {
		return run(args)
	}
	name := observedCommand(args)
	if name == "" {
		return run(args)
	}
	version := binaryVersion
	if !usageVersionPattern.MatchString(version) {
		version = "dev"
	}
	event := usageEvent{usageGroup: usageGroup{Command: name, Version: version, OS: runtime.GOOS, Mode: contextcli.DetectEnvironment(os.Getenv).Mode}}
	var auth userauth.CommandAuthUsage
	userauth.ObserveCommandAuth(&auth)
	var observation usageObservation
	observedUsage.Store(&observation)
	start := time.Now()
	err := run(args)
	event.Millis = time.Since(start).Milliseconds()
	userauth.ObserveCommandAuth(nil)
	observedUsage.Store(nil)
	if id := observation.requestID.Load(); id != nil {
		event.RequestID = *id
	} else if err == nil && slices.ContainsFunc(args, isHelpArg) {
		// Both terminal help and plain usage output can return success without
		// dispatching a command. Never suppress a real request or an error.
		return nil
	}
	event.Invocation = "command"
	if observation.dryRun.Load() {
		event.Invocation = "dry_run"
	}
	if err != nil {
		event.Exit = 1
		var reported reportedExit
		if errors.As(err, &reported) {
			event.Exit = reported.ExitCode()
		}
	}
	if event.Mode == contextcli.ModeUser {
		event.ApprovalTracking = true
		event.ProtectedRequest = observation.protected.Load()
		event.BrowserHandoffs = observation.handoffs.Browser.Load()
		event.DesktopHandoffs = observation.handoffs.Desktop.Load()
		event.DecisionHandoffs = observation.handoffs.Decision.Load()
	}
	event.AccessReused = auth.AccessReused.Load()
	event.ApprovalReused = auth.ApprovalReused.Load()
	event.NewApproval = auth.NewApproval.Load()
	event.Refreshed = auth.Refreshed.Load()
	event.Login = auth.Login.Load()
	event.Reauthenticated = auth.Reauthenticated.Load()
	// Diagnostics are optional. A full disk must not turn a saved change into a retry.
	_ = saveUsage(dir, time.Now().UTC(), event)
	return err
}
