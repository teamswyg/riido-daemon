package main

import (
	"github.com/teamswyg/riido-daemon/internal/cliconfig"
	"github.com/teamswyg/riido-daemon/internal/cliinstallation"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

// Carry only the resolved selectors. Never replay raw arguments, environment
// overrides, credentials or approval URLs in a command meant for the shell.
func userFollowUp(a contextcli.Args, command string) string {
	return followUpForChannel(currentInstallChannel(), a, command)
}

func followUpForChannel(channel string, a contextcli.Args, command string) string {
	line := cliinstallation.CommandName(channel) + " " + command
	if cliconfig.ValidProfile(a.Profile) {
		line += " --profile " + a.Profile
	}
	if cliconfig.ValidAuthOrigin(a.AuthOrigin) {
		line += " --auth-origin " + a.AuthOrigin
	}
	if a.NoInput {
		line += " --no-input"
	}
	return line
}
