//go:build linux

package main

import (
	"context"
	"os/exec"
)

// The installed portal helper reads one validated, public URI from stdin and
// keeps the D-Bus request alive until the desktop portal reports its response.
func openUserAuthorizationURI(ctx context.Context, address string) error {
	return runAuthorizationProcess(exec.CommandContext(ctx, "/usr/bin/python3", "-I", "/usr/libexec/riido-cli-open-authorization"), address)
}
