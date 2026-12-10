package supervisor

import (
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
)

func TestRuntimeCapabilityAttrsLoginMethod(t *testing.T) {
	cases := []struct {
		capability runtimeactor.Capability
		want       string
	}{
		{runtimeactor.Capability{Provider: "claude", Executable: "/Users/u/Library/Application Support/Claude/claude-code/2.1.0/claude.app/Contents/MacOS/claude"}, "desktop-app"},
		{runtimeactor.Capability{Provider: "claude", Executable: "/opt/homebrew/bin/claude"}, "cli"},
		{runtimeactor.Capability{Provider: "claude"}, ""},
		{runtimeactor.Capability{Provider: "cursor", Executable: "/usr/local/bin/cursor-agent"}, ""},
	}
	for _, tc := range cases {
		_, attrs := runtimeCapabilityMaps([]runtimeactor.Capability{tc.capability})
		if got := attrs["provider."+tc.capability.Provider+".login_method"]; got != tc.want {
			t.Errorf("%s %q login_method = %q, want %q", tc.capability.Provider, tc.capability.Executable, got, tc.want)
		}
	}
}
