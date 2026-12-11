package standalonecli

import (
	"context"
	"errors"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

var (
	ErrWriteConsentRequired = errors.New("workspace write consent is required")
	ErrWriteRefreshRequired = errors.New("workspace write access needs renewal")
)

func (s *Service) withWriteApproval(ctx context.Context, scope, workspace, parent string, submit func(*userauth.Client, userauth.Credential) error) error {
	if !userauth.IsWriteScope(scope) || submit == nil {
		return userapi.ErrInvalidRequest
	}
	slots, ok := s.store.(interface {
		workspaceWriteStore(string, string, string) (userauth.CredentialStore, error)
	})
	if !ok {
		return userauth.ErrStoreLocked
	}
	slot, err := slots.workspaceWriteStore(workspace, parent, scope)
	if err != nil {
		return err
	}
	writer, err := userauth.NewClient(userauth.Config{ClientID: "riido-cli", Resource: s.origin, Scopes: []string{scope}, HTTPClient: s.httpClient, Endpoints: userauth.Endpoints{AuthorizeURL: s.origin + "/oauth/authorize", TokenURL: s.origin + "/oauth/token", RevokeURL: s.origin + "/oauth/revoke"}})
	if err != nil {
		return err
	}
	manager := userauth.NewManager(writer, slot)
	grant, err := manager.WorkspaceWriteAccess(ctx, scope, func() (userauth.Credential, error) {
		if s.openBrowser == nil {
			return userauth.Credential{}, ErrWriteConsentRequired
		}
		installKey, err := s.store.EnsureInstallationKey(ctx, s.origin)
		if err != nil {
			return userauth.Credential{}, err
		}
		flow, err := writer.BeginWorkspaceWriteAuthorization(ctx, installKey, func(ctx context.Context, proof userauth.InstallationProof) (string, error) {
			return s.store.SignInstallationProof(ctx, installKey, proof)
		}, workspace, parent)
		if err != nil {
			return userauth.Credential{}, err
		}
		defer flow.Close()
		if err := s.openApproval(ctx, flow.URL); err != nil {
			return userauth.Credential{}, ErrBrowserUnavailable
		}
		return flow.Wait(ctx)
	})
	if err != nil {
		return err
	}
	if grant.Scope != scope || grant.TokenType != "Bearer" || grant.AccessToken == "" || grant.RefreshToken != "" {
		return userapi.ErrInvalidResponse
	}
	err = submit(writer, grant)
	if errors.Is(err, userauth.ErrReauthRequired) {
		if markErr := manager.RejectWorkspaceWrite(ctx, grant); markErr != nil {
			return markErr
		}
		return ErrWriteRefreshRequired
	}
	return err
}
