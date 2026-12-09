package acp

import (
	"context"
	"regexp"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge/detectutil"
)

var copilotVersionLine = regexp.MustCompile(`(?m)^GitHub Copilot CLI ([0-9]+\.[0-9]+\.[0-9]+)\.?\r?$`)

func providerVersion(ctx context.Context, exe, provider string) (string, string) {
	if provider != "copilot" {
		return detectutil.CLIVersionProbe(ctx, exe)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r := detectutil.VersionProbeStrict(ctx, exe, "--version")
	if !r.OK || r.ExitCode != 0 {
		return "", "version-probe-failed"
	}
	m := copilotVersionLine.FindStringSubmatch(r.Stdout)
	if len(m) != 2 {
		return "", "version-output-invalid"
	}
	return m[1], ""
}
