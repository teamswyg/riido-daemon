//go:build !windows

package main

import "time"

func waitIdleDaemonClosedUntil(socket string, deadline time.Time) bool {
	return waitDaemonSocketClosedUntil(socket, deadline)
}
