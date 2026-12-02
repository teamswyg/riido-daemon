package main

import (
	"os"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
)

func main() {
	if len(os.Args) != 1 || securecredential.ServeWindowsCustody() != nil {
		os.Exit(1)
	}
}
