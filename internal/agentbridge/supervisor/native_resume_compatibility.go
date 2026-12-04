package supervisor

import (
	"regexp"
	"strconv"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/runtimeactor"
	"github.com/teamswyg/riido-daemon/internal/workdir"
)

// Compatibility applies only between executions. Current-runtime admission,
// authentication, capability checks and live binary fencing remain authoritative.
func (a *Actor) compatibleCodexResume(record workdir.NativeSession, runtimeID string, current runtimeactor.Capability) bool {
	old := record.RuntimeHint.Contract
	return record.Provider == "codex" && current.Provider == "codex" &&
		current.Available && current.SupportsResume && current.CapabilityFingerprint != "" &&
		old.RuntimeID != "" && old.RuntimeID == runtimeID &&
		old.PolicyBundleVersion != "" && old.PolicyBundleVersion == a.cfg.PolicyBundleVersion &&
		old.ProtocolKind == "codex-app-server" && old.ProtocolKind == current.ProtocolKind &&
		old.AdapterID == "codex" && old.AdapterID == current.AdapterID &&
		old.AdapterVersion != "" && old.AdapterVersion == current.AdapterVersion &&
		old.ProtocolVersion != "" && old.ProtocolVersion == current.ProtocolVersion &&
		newerStableCodex(old.ProviderVersion, current.Version)
}

var stableCodexVersion = regexp.MustCompile(`^codex-cli (0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func newerStableCodex(original, current string) bool {
	parse := func(value string) ([3]uint64, bool) {
		parts := stableCodexVersion.FindStringSubmatch(value)
		var version [3]uint64
		if len(parts) != 4 {
			return version, false
		}
		for i := range version {
			n, err := strconv.ParseUint(parts[i+1], 10, 64)
			if err != nil {
				return version, false
			}
			version[i] = n
		}
		return version, true
	}
	old, oldOK := parse(original)
	next, nextOK := parse(current)
	return oldOK && nextOK && old[0] == next[0] && (next[1] > old[1] || next[1] == old[1] && next[2] > old[2])
}
