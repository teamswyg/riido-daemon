package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunUpdateWindowsPreservesInstall(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		for _, layout := range []string{"registered", "desktop", "zip", "unix-name-control"} {
			for _, mode := range []string{"check", "apply"} {
				t.Run(arch+"/"+layout+"/"+mode, func(t *testing.T) {
					h, root, hits := updateHarness(t, nil, "v0.1.39")
					h.io.updateGOOS, h.io.updateGOARCH = "windows", arch
					exe := filepath.Join(root, "riido.exe")
					if layout == "desktop" {
						exe = filepath.Join(root, "resources", "daemon", "riido.exe")
					}
					if layout == "unix-name-control" {
						exe = filepath.Join(root, "riido")
					}
					if err := os.MkdirAll(filepath.Dir(exe), 0o700); err != nil {
						t.Fatal(err)
					}
					if layout != "unix-name-control" {
						if err := os.Rename(filepath.Join(root, "riido"), exe); err != nil {
							t.Fatal(err)
						}
					}
					if layout == "registered" || layout == "desktop" {
						if err := os.Remove(filepath.Join(root, "VERSION")); err != nil {
							t.Fatal(err)
						}
					}
					h.io.executable = func() (string, error) { return exe, nil }
					files := map[string][]byte{exe: []byte("old-binary"), filepath.Join(root, "fixture-settings"): []byte("retained")}
					if layout != "desktop" {
						files[filepath.Join(filepath.Dir(exe), "riido-cli-auth-helper.exe")] = []byte("helper-fixture")
					}
					for p, b := range files {
						if err := os.WriteFile(p, b, 0o600); err != nil {
							t.Fatal(err)
						}
					}
					args := []string{"--json"}
					if mode == "check" {
						args = append(args, "--check")
					}
					err := runUpdate(h.io, args)
					response := h.stdout.String()
					if *hits != 0 || err == nil || !strings.Contains(response, `"code": "UNSUPPORTED"`) {
						t.Fatal("unexpected behavior, inspect before updating baseline")
					}
					for p, want := range files {
						got, readErr := os.ReadFile(p)
						if readErr != nil || !bytes.Equal(got, want) {
							t.Fatalf("changed %s: %v", filepath.Base(p), readErr)
						}
					}
					if strings.Contains(response, "install-riido-daemon.sh") || strings.Contains(response, "curl") ||
						!strings.Contains(response, "Windows") || !strings.Contains(response, "Desktop") ||
						!strings.Contains(response, "관리자") {
						t.Fatalf("expected Windows guidance without shell installer, got %s", response)
					}
				})
			}
		}
	}
}
