package standalonecli

import (
	"context"
	"errors"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type LoginResult struct {
	Reused        bool             `json:"reused,omitempty"`
	Mode          string           `json:"mode"`
	Authenticated bool             `json:"authenticated"`
	APIOrigin     string           `json:"api_origin"`
	AuthOrigin    string           `json:"auth_origin"`
	Profile       string           `json:"profile,omitempty"`
	Identity      userapi.Identity `json:"identity"`
	Warnings      []string         `json:"warnings,omitempty"`
	NextAction    string           `json:"next_action,omitempty"`
}

// ResumeBrowserLogin never starts an approval or replaces a grant. Only a
// missing or expired login should cause the caller to request a new one.
func (s *Service) ResumeBrowserLogin(ctx context.Context) (LoginResult, error) {
	if s.authOrigin != userauth.AuthOriginBrowser {
		return LoginResult{}, userapi.ErrInvalidRequest
	}
	present, err := s.store.Status(ctx)
	if err != nil || !present {
		return LoginResult{}, err
	}
	var identity userapi.Identity
	err = s.manager.WithLoginSession(ctx, s.authOrigin, func(client userauth.SessionReadClient, accountID string) error {
		reader := s.reader
		reader.Client = client
		current, err := reader.Whoami(ctx)
		if err != nil {
			return err
		}
		if current.ID != accountID {
			return userapi.ErrInvalidResponse
		}
		identity = current
		return nil
	})
	if errors.Is(err, userauth.ErrNotAuthenticated) || errors.Is(err, userauth.ErrReauthRequired) || errors.Is(err, userapi.ErrAuthentication) {
		return LoginResult{}, nil
	}
	if err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Reused: true, Mode: "user", Authenticated: true, APIOrigin: s.origin, AuthOrigin: s.authOrigin, Identity: identity}, nil
}

func (s *Service) Login(ctx context.Context) (LoginResult, error) {
	if err := ctx.Err(); err != nil {
		return LoginResult{}, err
	}
	if _, err := s.store.Status(ctx); err != nil {
		return LoginResult{}, err
	}
	key, err := s.store.EnsureInstallationKey(ctx, s.origin)
	if err != nil {
		return LoginResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return LoginResult{}, err
	}
	flow, err := s.beginLogin(ctx, key)
	if err != nil {
		return LoginResult{}, err
	}
	defer flow.Close()
	credential, err := flow.Wait(ctx)
	if err != nil {
		return LoginResult{}, err
	}
	identity, verified, err := s.verifyNewGrant(ctx, credential)
	if err != nil {
		s.cleanupNewGrant(ctx, verified)
		return LoginResult{}, err
	}
	credential = verified
	credential.Binding = &userauth.CredentialBinding{Resource: s.origin, ClientID: "riido-cli", AccountID: identity.ID, KeyFingerprint: key.KeyFingerprint, AuthOrigin: s.authOrigin}
	if !credential.Binding.Valid() {
		s.cleanupNewGrant(ctx, credential)
		return LoginResult{}, userauth.ErrReauthRequired
	}
	loginErr := s.manager.Login(ctx, credential)
	partial := errors.Is(loginErr, userauth.ErrPreviousGrantRevocationFailed)
	if loginErr != nil && !partial {
		s.cleanupNewGrant(ctx, credential)
		return LoginResult{}, loginErr
	}
	result := LoginResult{Mode: "user", Authenticated: true, APIOrigin: s.origin, AuthOrigin: s.authOrigin, Identity: identity}
	if partial {
		result.Warnings = []string{"previous_grant_revocation_failed"}
	}
	return result, nil
}

func (s *Service) cleanupNewGrant(ctx context.Context, credential userauth.Credential) {
	cleanup, cancel := cleanupContext(ctx)
	defer cancel()
	token := credential.RefreshToken
	if token == "" {
		token = credential.AccessToken
	}
	_ = s.client.Revoke(cleanup, token)
}

func cleanupContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
}
