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

// Login always requires an interactive terminal. It accepts a method flag,
// not the --auth-origin selector used on reads. Keep machine hints stable.
func loginFollowUp(a contextcli.Args) string {
	if a.JSON || !cliconfig.ValidProfile(a.Profile) {
		return "riido auth login"
	}
	method := "--browser"
	if a.AuthOrigin == "desktop" {
		method = "--desktop"
	}
	return userFollowUp(contextcli.Args{Options: contextcli.Options{Profile: a.Profile}}, "auth login "+method)
}

func browserLoginFollowUp(a contextcli.Args) string {
	if a.JSON || !cliconfig.ValidProfile(a.Profile) {
		return "riido auth login --browser"
	}
	a.AuthOrigin = "browser"
	return loginFollowUp(a)
}

// Device status checks can stay unattended. Starting a new approval is an
// explicit human action, so its suggested command must accept interaction.
func deviceRetry(a contextcli.Args, command string) string {
	if a.JSON || !cliconfig.ValidProfile(a.Profile) {
		return "riido " + command
	}
	return userFollowUp(a, command)
}

func deviceApproval(a contextcli.Args, command string) string {
	a.NoInput = false
	return deviceRetry(a, command)
}
