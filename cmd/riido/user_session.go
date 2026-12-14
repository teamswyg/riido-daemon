package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/cliconfig"
	"github.com/teamswyg/riido-daemon/internal/cliui"
	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// Personal writes can spend most of their time waiting for the person at the
// browser. Explicit flag, environment and profile timeouts all take precedence.
func userWriteTimeout(args contextcli.Args, needsApproval bool) time.Duration {
	if needsApproval && !args.NoInput && !args.HasValue("--timeout") {
		return userauth.DefaultAuthorizationTimeout
	}
	return args.Timeout
}

const cliAPIOriginEnv = "RIIDO_CLI_API_URL"

// A body pipe supplies data. Only an explicit prompt request can use the
// foreground controlling terminal separately for the usual device approval.
func canPromptForUserSession(args contextcli.Args, stdin, stderr *os.File) bool {
	if args.NoInput || !cliui.ForegroundTerminal(stderr) {
		return false
	}
	if cliui.ForegroundTerminal(stdin) {
		return true
	}
	if !args.Bool("--prompt") || args.Value("--description-file") != "-" {
		return false
	}
	terminalPath := "/dev/tty"
	if runtime.GOOS == "windows" {
		terminalPath = "CONIN$"
	}
	terminal, err := os.Open(terminalPath)
	if err != nil {
		return false
	}
	defer terminal.Close()
	return cliui.ForegroundTerminal(terminal)
}

func (c contextIO) openUserSession(args contextcli.Args) (*standalonecli.Service, error) {
	s, err := c.newUserSession(args)
	if err != nil || args.WorkURL == nil {
		return s, err
	}
	return s.ForWorkURL(*args.WorkURL), nil
}

func (c contextIO) newUserSession(args contextcli.Args) (*standalonecli.Service, error) {
	if args.SettingsResolved && args.APIOrigin == "" {
		return nil, cliconfig.ErrInvalid
	}
	authOrigin := args.AuthOrigin
	if authOrigin == "" && !args.SettingsResolved {
		authOrigin = userauth.AuthOriginBrowser
	}
	if !cliconfig.ValidAuthOrigin(authOrigin) {
		return nil, cliconfig.ErrInvalid
	}
	if c.userSession != nil {
		return c.userSession(args)
	}
	origin, _, err := c.userAPIOrigin(args)
	if err != nil {
		return nil, err
	}
	executable, err := c.executable()
	if err != nil {
		return nil, securecredential.ErrUnavailable
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return nil, securecredential.ErrUnavailable
	}
	var configDir, cacheDir string
	switch runtime.GOOS {
	case "darwin", "linux":
		configDir, err = os.UserConfigDir()
	case "windows":
		cacheDir, err = os.UserCacheDir()
	default:
		return nil, securecredential.ErrUnavailable
	}
	if err != nil {
		return nil, securecredential.ErrUnavailable
	}
	helper, locks, err := userSessionPathsForOS(runtime.GOOS, executable, configDir, cacheDir)
	if err != nil {
		return nil, err
	}
	stdin, _ := c.stdin.(*os.File)
	stderr, _ := c.stderr.(*os.File)
	interactive := canPromptForUserSession(args, stdin, stderr)
	native := securecredential.NewPlatformStore(helper, locks, interactive)
	obs := observedUsage.Load()
	if obs != nil {
		native.ProtectedRequest = &obs.protected
	}
	store, err := standalonecli.NewProtectedStore(native, origin, authOrigin)
	if err != nil {
		return nil, err
	}
	config := standalonecli.Config{APIOrigin: origin, AuthOrigin: authOrigin, Store: store}
	if obs != nil {
		config.ApprovalUsage = &obs.handoffs
	}
	if interactive {
		config.OpenBrowser = openUserBrowser
		config.OnApprovalWait = c.approvalWaitNotice(args.JSON)
		if !args.JSON {
			config.OnPermissionRequest = c.permissionRequest
		}
		config.OpenDesktop = openUserDesktop
	}
	return standalonecli.New(config)
}

func openUserDesktop(ctx context.Context, request userauth.DesktopAuthorizationRequest) error {
	return openUserDesktopWith(ctx, request, openUserAuthorizationURI)
}

func openUserBrowser(ctx context.Context, address string) error {
	return openUserBrowserWith(ctx, address, openUserAuthorizationURI)
}

// userAPIOrigin validates the same OAuth resource without opening storage or
// contacting the network. Invalid input is never returned to diagnostics.
func (c contextIO) userAPIOrigin(args ...contextcli.Args) (string, string, error) {
	if len(args) > 0 && args[0].SettingsResolved {
		if args[0].APIOrigin == "" {
			return "", args[0].APIOriginSource, cliconfig.ErrInvalid
		}
		return args[0].APIOrigin, args[0].APIOriginSource, nil
	}
	origin := strings.TrimSpace(c.getenv(cliAPIOriginEnv))
	source := "environment"
	if origin == "" {
		origin = cliconfig.DefaultAPIOrigin(cliconfig.DefaultProfile())
		source = "default"
	}
	origin = strings.TrimRight(origin, "/")
	_, err := userauth.NewClient(userauth.Config{ClientID: "riido-cli", Resource: origin, Scopes: []string{"read"}, Endpoints: userauth.Endpoints{AuthorizeURL: origin + "/oauth/authorize", TokenURL: origin + "/oauth/token", RevokeURL: origin + "/oauth/revoke"}})
	if err != nil {
		return "", source, err
	}
	return origin, source, nil
}
