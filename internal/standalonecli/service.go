// Package standalonecli connects protected CLI authentication to user APIs.
package standalonecli

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

var (
	ErrBrowserUnavailable     = errors.New("could not open the authorization browser")
	ErrDesktopUnavailable     = errors.New("could not open the Riido Desktop authorization handoff")
	ErrLogoutRemoteIncomplete = errors.New("local credentials were removed but server revocation was not confirmed")
)

type Store interface {
	userauth.CredentialStore
	Status(context.Context) (bool, error)
	EnsureInstallationKey(context.Context, string) (userauth.InstallationKey, error)
	SignInstallationProof(context.Context, userauth.InstallationKey, userauth.InstallationProof) (string, error)
}

// ApprovalUsage counts successful handoffs within one command. The user's
// decision is separate and may still be pending when the process exits.
type ApprovalUsage struct {
	Browser  atomic.Uint32
	Desktop  atomic.Uint32
	Decision atomic.Uint32
}

type Config struct {
	ApprovalUsage *ApprovalUsage
	APIOrigin     string
	AuthOrigin    string
	Store         Store
	OpenBrowser   func(context.Context, string) error
	// OnApprovalWait is called after a successful browser launch only when
	// the CLI waits for OAuth or device authorization.
	OnApprovalWait      func()
	OnPermissionRequest func(scope string, bundled bool)
	OpenDesktop         func(context.Context, userauth.DesktopAuthorizationRequest) error
	HTTPClient          *http.Client
}
type Service struct {
	approvalUsage         *ApprovalUsage
	workURL               *contextcli.WorkURL
	client                *userauth.Client
	manager               *userauth.Manager
	reader                userapi.Reader
	store                 Store
	origin                string
	authOrigin            string
	httpClient            *http.Client
	openBrowser           func(context.Context, string) error
	onApprovalWait        func()
	onPermissionRequest   func(string, bool)
	singleUseConfirmation func() error
	openDesktop           func(context.Context, userauth.DesktopAuthorizationRequest) error
}

func New(config Config) (*Service, error) {
	origin := strings.TrimRight(config.APIOrigin, "/")
	if config.AuthOrigin == "" {
		config.AuthOrigin = userauth.AuthOriginBrowser
	}
	if config.AuthOrigin != userauth.AuthOriginBrowser && config.AuthOrigin != userauth.AuthOriginDesktop {
		return nil, &userauth.Error{Code: "INVALID_CONFIG"}
	}
	client, err := userauth.NewClient(userauth.Config{Rolling: userauth.RollingClient(), ClientID: "riido-cli", Resource: origin, Scopes: []string{"read"}, HTTPClient: config.HTTPClient, Endpoints: userauth.Endpoints{AuthorizeURL: origin + "/oauth/authorize", TokenURL: origin + "/oauth/token", RevokeURL: origin + "/oauth/revoke"}})
	if err != nil {
		return nil, err
	}
	if config.Store == nil {
		return nil, userauth.ErrStoreLocked
	}
	manager := userauth.NewManager(client, config.Store)
	return &Service{httpClient: config.HTTPClient, client: client, manager: manager, reader: userapi.Reader{Endpoint: origin + "/graphql", Client: manager}, store: config.Store, origin: origin, authOrigin: config.AuthOrigin, openBrowser: config.OpenBrowser, onApprovalWait: config.OnApprovalWait, onPermissionRequest: config.OnPermissionRequest, openDesktop: config.OpenDesktop, approvalUsage: config.ApprovalUsage}, nil
}

// Settings use openBrowser directly. One-off decisions have their own
// handoff and don't show the OAuth wait notice.
func (s *Service) openDecision(ctx context.Context, address string) error {
	if err := s.openBrowser(ctx, address); err != nil {
		return err
	}
	if s.approvalUsage != nil {
		s.approvalUsage.Decision.Add(1)
	}
	return nil
}

func (s *Service) openApproval(ctx context.Context, address string) error {
	if err := s.openBrowser(ctx, address); err != nil {
		return err
	}
	if s.approvalUsage != nil {
		s.approvalUsage.Browser.Add(1)
	}
	if s.onApprovalWait != nil {
		s.onApprovalWait()
	}
	return nil
}

// ForWorkURL creates a read view for one CLI invocation, retaining the same
// credential manager. Resolving the URL and reading the record share a session.
func (s Service) ForWorkURL(link contextcli.WorkURL) *Service {
	s.workURL = &link
	return &s
}

func (s *Service) Whoami(ctx context.Context) (userapi.Identity, error) { return s.reader.Whoami(ctx) }
func (s *Service) Work(ctx context.Context, id, teamID string, workspace ...string) (userapi.Work, error) {
	return readWorkReference(ctx, s, id, teamID, workspace, false, func(r userapi.Reader, id, team string) (userapi.Work, error) { return r.Work(ctx, id, team) })
}
