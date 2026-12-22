package acp

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/detectutil"
)

func (a Adapter) managed() bool { return a.Provider == "muse" || a.Provider == "gemini_google" }

var (
	activationID = regexp.MustCompile("^[a-f0-9-]{36}$")
	artifactID   = regexp.MustCompile("^[a-f0-9]{64}$")
)

// Only Desktop can publish a verified, signed-in installation here. Never
// resolve a similarly named command on PATH for a managed binding.
func managedExecutable(provider string) (string, string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", ""
	}
	dir := filepath.Join(home, ".riido", "managed-runtimes", provider)
	active, err := os.ReadFile(filepath.Join(dir, "active"))
	digest, activation, found := strings.Cut(string(active), ":")
	if err != nil || !found || !artifactID.MatchString(digest) || !activationID.MatchString(activation) {
		return "", ""
	}
	name := provider
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe, _ := detectutil.ResolveExecutable("", filepath.Join(dir, digest, name))
	return exe, activation
}

// ActivationChanged is checked by the background worker before running
// probes. A signed-out account should not hash a large binary on every status.
func (a Adapter) ActivationChanged(previous string) bool {
	if !a.managed() {
		return true
	}
	_, active := managedExecutable(a.Provider)
	return previous != active
}

func geminiModels(models []Model) []Model {
	var out []Model
	for _, m := range models {
		if strings.HasPrefix(strings.ToLower(m.Label), "gemini ") || strings.HasPrefix(strings.ToLower(m.ID), "gemini-") {
			out = append(out, m)
		}
	}
	return out
}

func containsModel(models []Model, id string) bool {
	for _, m := range models {
		if m.ID == id {
			return true
		}
	}
	return false
}
