package main

import (
	"os"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--renewal-service" {
		if runService() != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) != 1 || securecredential.ServeWindowsCustody() != nil {
		os.Exit(1)
	}
}
