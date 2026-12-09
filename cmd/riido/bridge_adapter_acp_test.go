package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestACPAdaptersHonorDesktopExecutableOverride(t *testing.T) {
	for _, provider := range []string{"gemini", "copilot", "antigravity"} {
		t.Setenv("RIIDO_"+strings.ToUpper(provider)+"_PATH", filepath.Join(t.TempDir(), "missing-custom-cli"))
		for _, adapters := range [][]agentbridge.Adapter{builtinAgentAdapters(), builtinDaemonAgentAdapters("")} {
			for _, adapter := range adapters {
				if adapter.Name() != provider {
					continue
				}
				got, err := adapter.Detect(context.Background(), agentbridge.DetectEnv{})
				if err != nil || got.Available || got.DiagnosticCode != "executable-missing" {
					t.Fatalf("%s ignored override: %+v %v", provider, got, err)
				}
				if providerDefaultExecutable(provider) == "" {
					t.Fatalf("missing executable label for %s", provider)
				}
			}
		}
	}
}
