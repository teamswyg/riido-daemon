//go:build !darwin && !windows && !linux

package main

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func openUserAuthorizationURI(context.Context, string) error {
	return standalonecli.ErrBrowserUnavailable
}
