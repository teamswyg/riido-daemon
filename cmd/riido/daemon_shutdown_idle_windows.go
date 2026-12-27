package main

import (
	"time"

	"github.com/teamswyg/riido-daemon/internal/riidoapi"
)

// A new pipe instance is created on each Accept. Allow for the gap between
// instances and never infer shutdown from a busy pipe or failed access.
func waitIdleDaemonClosedUntil(socket string, deadline time.Time) bool {
	var missingSince time.Time
	for time.Now().Before(deadline) {
		missing := riidoapi.WindowsNamedPipeAbsent(socket)
		now := time.Now()
		if !now.Before(deadline) {
			return false
		}
		switch {
		case !missing:
			missingSince = time.Time{}
		case missingSince.IsZero():
			missingSince = now
		case now.Sub(missingSince) >= 100*time.Millisecond:
			return true
		}
		time.Sleep(min(daemonShutdownPollInterval, time.Until(deadline)))
	}
	return false
}
