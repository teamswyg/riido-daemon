package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// Windows gives a short-lived copy of the CLI a public OAuth request on stdin,
// keeping it out of the process command line and bounding a stalled shell call.
func dispatchAuthorizationInput(ctx context.Context, input io.Reader, launch authorizationLauncher) error {
	const maxURI = 16 << 10
	raw, err := io.ReadAll(io.LimitReader(input, maxURI+1))
	if err != nil || len(raw) == 0 || len(raw) > maxURI {
		return standalonecli.ErrBrowserUnavailable
	}
	address := string(raw)
	for _, prefix := range []string{"riido-cli-auth://cli/authorize/v1?request=", "riido-staging-cli-auth://cli/authorize/v1?request="} {
		if encoded, ok := strings.CutPrefix(address, prefix); ok {
			data, err := base64.RawURLEncoding.DecodeString(encoded)
			var request userauth.DesktopAuthorizationRequest
			if err != nil || json.Unmarshal(data, &request) != nil {
				return standalonecli.ErrBrowserUnavailable
			}
			// Re-derive the entire canonical URI, including the scheme, from
			// the typed request; never forward arbitrary deep links.
			want, err := request.LaunchURL()
			if err != nil || want != address {
				return standalonecli.ErrBrowserUnavailable
			}
			return openUserDesktopWith(ctx, request, launch)
		}
	}
	return openUserBrowserWith(ctx, address, launch)
}

// runAuthorizationProcess sends the public URI through a private pipe. On
// cancellation CommandContext kills the dispatcher and WaitDelay bounds pipes.
func runAuthorizationProcess(command *exec.Cmd, address string) error {
	command.Stdin = strings.NewReader(address)
	command.WaitDelay = time.Second
	return command.Run()
}
