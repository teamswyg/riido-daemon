//go:build linux

package main

import (
	"context"
	"errors"
	"os"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
)

func main() {
	if err := securecredential.ServeLinuxCustody(); err != nil && !errors.Is(err, context.Canceled) {
		os.Exit(1)
	}
}
