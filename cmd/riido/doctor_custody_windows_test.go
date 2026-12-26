package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestWindowsDoctorUnregistered(t *testing.T) {
	for _, paired := range []bool{false, true} {
		root := t.TempDir()
		exe := filepath.Join(root, "riido.exe")
		if err := os.WriteFile(exe, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
		if paired {
			if err := os.WriteFile(filepath.Join(root, "riido-cli-auth-helper.exe"), []byte("fixture"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		h := newContextHarness(t, nil)
		h.io.executable = func() (string, error) { return exe, nil }
		checks := h.io.doctorInstallation(contextcli.Environment{Mode: contextcli.ModeUser})
		status := map[string]doctorStatus{}
		for _, check := range checks {
			status[check.Name] = check.Status
		}
		if status["helper_bundle"] != doctorFail || status["package_version"] != doctorSkip || status["install_channel"] != doctorSkip || status["helper_signature"] != "" {
			t.Errorf("unregistered installation (paired=%t): %v", paired, status)
		}
		agent := h.io.doctorInstallation(contextcli.Environment{Mode: contextcli.ModeAgent})
		if len(agent) != 2 || agent[1].Status != doctorSkip {
			t.Fatal("agent ran a personal diagnostic")
		}
	}
}

func TestWindowsStorageFailureGuidance(t *testing.T) {
	for _, err := range []error{securecredential.ErrUnavailable, &userauth.Error{Code: "STORAGE_ERROR"}} {
		got := userAuthErrorFor(contextcli.Args{}, err)
		if !strings.Contains(got.NextAction, "riido doctor") || strings.Contains(got.Message, "도우미가 없습니다") {
			t.Errorf("lost diagnostic guidance: %v", got)
		}
	}
	if got := userAuthErrorFor(contextcli.Args{}, userauth.ErrConfirmationCancelled); got.Reason != "DEVICE_CONFIRMATION_CANCELLED" {
		t.Fatal("cancellation must remain separate")
	}
}
