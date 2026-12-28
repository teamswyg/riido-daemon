//go:build riido_windows_renewal

package main

import "github.com/teamswyg/riido-daemon/internal/securecredential"

func runService() error { return securecredential.RunWindowsRenewalService() }
