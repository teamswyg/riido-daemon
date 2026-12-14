package claude

import (
	"os"
	"testing"
)

// Both cases run the real CLI against a local fixture API and an isolated
// config. The only executed shell command is sleep; no deployment is started.
func TestClaudeSilentToolWaitNativeCLI(t *testing.T) {
	executable := os.Getenv("RIIDO_TEST_CLAUDE_EXECUTABLE")
	if executable == "" {
		t.Skip("set RIIDO_TEST_CLAUDE_EXECUTABLE to a native Claude binary")
	}
	for _, legacy := range []bool{true, false} {
		name := "bounded-wait"
		if legacy {
			name = "legacy-idle-reproduction"
		}
		t.Run(name, func(t *testing.T) {
			testClaudeNativeStartup(t, executable, PermissionModeBypassDangerous, "Run the fixture wait, then reply OK.", nativeStartupOptions{silentWait: true, disableGrace: legacy})
		})
	}
}
