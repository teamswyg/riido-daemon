package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
	"github.com/teamswyg/riido-daemon/internal/process"
)

func TestClaudeRuntimeModelsSurviveBackgroundRefresh(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX shell")
	}
	executable := filepath.Join(t.TempDir(), "claude-fixture")
	actor, err := runtimeactor.New(runtimeactor.Config{
		RuntimeID:              "example-daemon:claude",
		Models:                 daemonRuntimeModels("claude"),
		RefreshModels:          refreshDaemonRuntimeModels,
		Adapters:               []agentbridge.Adapter{claudeModelInventoryAdapter{executable: executable}},
		Process:                process.NewFake(),
		CapabilityRefreshEvery: -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := actor.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		if err := actor.Stop(stopCtx); err != nil {
			t.Error(err)
		}
	})
	status, err := actor.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertClaudeBaselineModels(t, status.Models)
	lastModels := status.Models

	for _, tc := range []struct {
		name, output, exitCode string
		wantIDs                []string
	}{
		{
			name:     "failed first probe retains startup catalog",
			output:   "  --model <model>  Examples: 'opus', 'sonnet', 'claude-unusable-example'",
			exitCode: "1",
		},
		{
			name:     "successful help omits haiku and adds a CLI model",
			output:   "  --model <model>  Examples: 'opus', 'sonnet', 'claude-sonnet-example'",
			exitCode: "0",
			wantIDs:  []string{"claude-sonnet-example", "haiku", "opus", "sonnet"},
		},
		{
			name:     "failed probe retains refreshed catalog",
			output:   "  --model <model>  Examples: 'claude-unusable-example'",
			exitCode: "1",
		},
		{
			name:     "unparseable help retains refreshed catalog",
			output:   "Claude Code help unavailable",
			exitCode: "0",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := "#!/bin/sh\n[ \"$#\" -eq 1 ] && [ \"$1\" = '--help' ] || exit 2\ncat <<'HELP'\n" + tc.output + "\nHELP\nexit " + tc.exitCode + "\n"
			if err := os.WriteFile(executable, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			// RefreshCapability waits for the actor's background probe to commit.
			if err := actor.RefreshCapability(ctx, "claude"); err != nil {
				t.Fatal(err)
			}
			status, err := actor.Status(ctx)
			if err != nil {
				t.Fatal(err)
			}
			assertClaudeBaselineModels(t, status.Models)
			if tc.wantIDs != nil {
				assertClaudeModelIDs(t, status.Models, tc.wantIDs)
				for _, model := range status.Models {
					if model.ModelID == "claude-sonnet-example" && model.Label != "Claude Sonnet Example" {
						t.Errorf("CLI model label = %q", model.Label)
					}
				}
			} else if !reflect.DeepEqual(status.Models, lastModels) {
				t.Fatalf("refresh discarded prior models: got %+v, want %+v", status.Models, lastModels)
			}
			lastModels = status.Models
		})
	}
}

// Only detection is synthetic; the actor and model discovery use their real paths.
type claudeModelInventoryAdapter struct {
	agentbridge.Adapter
	executable string
}

func (claudeModelInventoryAdapter) Name() string { return "claude" }

func (a claudeModelInventoryAdapter) Detect(context.Context, agentbridge.DetectEnv) (agentbridge.DetectResult, error) {
	return agentbridge.DetectResult{Available: true, Version: "2.1.150", Executable: a.executable}, nil
}
