package main

import (
	"context"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/provider/claude"
	"github.com/teamswyg/riido-daemon/internal/provider/codex"
	"github.com/teamswyg/riido-daemon/internal/provider/cursor"
	"github.com/teamswyg/riido-daemon/internal/provider/openclaw"
)

func TestRegisteredAdaptersBuildStartForDaemonRuntime(t *testing.T) {
	for _, adapter := range builtinAgentAdapters() {
		exe := ""
		if adapter.Name() == "gemini_google" || adapter.Name() == "muse" {
			if _, err := adapter.BuildStart(agentbridge.StartRequest{}); err == nil {
				t.Fatal("managed binding without activation")
			}
			exe = "/fixture/" + adapter.Name()
		}
		cmd, err := adapter.BuildStart(agentbridge.StartRequest{
			Executable: exe,
			TaskID:     "task-" + adapter.Name(),
			Prompt:     "do the thing",
			Cwd:        "/tmp/work",
		})
		if err != nil {
			t.Fatalf("%s BuildStart: %v", adapter.Name(), err)
		}
		if cmd.Executable == "" {
			t.Fatalf("%s executable empty", adapter.Name())
		}
		assertBridgeAdapterStart(t, adapter.Name(), cmd)
	}
}

func TestDaemonRegisteredClaudeUsesBetaFullAccess(t *testing.T) {
	cmd, err := builtinDaemonAgentAdapters("/tmp/agentd.sock")[0].BuildStart(agentbridge.StartRequest{
		TaskID: "task-claude",
		Prompt: "do the thing",
		Cwd:    "/tmp/work",
	})
	if err != nil {
		t.Fatalf("daemon claude BuildStart: %v", err)
	}
	args := strings.Join(cmd.Args, " ")
	if !strings.Contains(args, "--permission-mode bypassPermissions") {
		t.Fatalf("daemon claude must use beta full-access mode, got %q", args)
	}
}

func assertBridgeAdapterStart(t *testing.T, name string, cmd agentbridge.StartCommand) {
	t.Helper()
	args := strings.Join(cmd.Args, " ")
	switch name {
	case "muse":
		if args != "acp" || !strings.Contains(strings.Join(cmd.Env, " "), "MUSE_EXPERIMENTAL_ACP=on") {
			t.Fatal(cmd)
		}
	case "gemini_google":
		if args != "acp --process-per-session" {
			t.Fatal(cmd)
		}
	case claude.Name:
		assertClaudeBridgeStart(t, args)
	case codex.Name:
		assertCodexBridgeStart(t, cmd.Args, args, cmd.Env)
	case openclaw.Name:
		if !strings.Contains(args, "agent exec --json") {
			t.Fatalf("openclaw daemon adapter must use isolated agent exec: %v", cmd.Args)
		}
	case cursor.Name:
		if strings.Contains(args, "--yolo") {
			t.Fatalf("cursor daemon adapter must not default to --yolo: %v", cmd.Args)
		}
	}
}

func assertClaudeBridgeStart(t *testing.T, args string) {
	t.Helper()
	if !strings.Contains(args, "--permission-mode default") {
		t.Fatalf("claude daemon adapter must use provider approval mode, got %q", args)
	}
	if strings.Contains(args, "bypassPermissions") {
		t.Fatalf("claude daemon adapter must not default to bypassPermissions: %q", args)
	}
	if strings.Contains(args, "acceptEdits") {
		t.Fatalf("claude daemon adapter must not rely on local edit approval shortcuts: %q", args)
	}
}

func TestClaudeHostPinDoesNotBroadenApprovalMode(t *testing.T) {
	t.Setenv("RIIDO_CLAUDE_PATH", "/no/explicit/claude")
	result, err := (bridgeClaudeAdapter{}).Detect(context.Background(), agentbridge.DetectEnv{})
	if err != nil || result.Available {
		t.Fatalf("invalid host pin fell back: %+v %v", result, err)
	}
	command, err := (bridgeClaudeAdapter{}).BuildStart(agentbridge.StartRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(command.Args, " "), "--permission-mode default") {
		t.Fatalf("host pin broadened approval mode: %v", command.Args)
	}
}
