package saasplane

import (
	"strings"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func terminalFailureIsProviderAuthentication(status agentbridge.ResultStatus, message string) bool {
	if status != agentbridge.ResultFailed && status != agentbridge.ResultBlocked {
		return false
	}
	normalized := strings.ToLower(strings.TrimSpace(message))
	for _, marker := range []string{
		"not logged in", "please run /login", "claude auth login",
		"failed to authenticate", "invalid authentication credentials",
	} {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return strings.Contains(normalized, "401") && strings.Contains(normalized, "authentication")
}
