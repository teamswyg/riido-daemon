package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The release workflow builds the checked-out CLI once. Local documentation
// generation can still run directly against source without installing it.
func runCLICommand(repo string, args ...string) (string, string, error) {
	bin := os.Getenv("RIIDO_TEST_CLI_BINARY")
	command := "riido " + strings.Join(args, " ")
	if bin == "" {
		bin = "go"
		args = append([]string{"run", "./cmd/riido"}, args...)
		command = "go " + strings.Join(args, " ")
	} else if !filepath.IsAbs(bin) {
		return "", command, fmt.Errorf("RIIDO_TEST_CLI_BINARY must be an absolute path")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		return "", command, fmt.Errorf("%s: %w", command, err)
	}
	return string(out), command, nil
}
