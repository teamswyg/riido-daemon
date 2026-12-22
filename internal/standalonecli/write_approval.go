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

func (s *Service) workspaceWriter(scope string) (*userauth.Client, error) {
	return userauth.NewClient(userauth.Config{Rolling: userauth.RollingClient(), ClientID: "riido-cli", Resource: s.origin, Scopes: []string{scope}, HTTPClient: s.httpClient, Endpoints: userauth.Endpoints{AuthorizeURL: s.origin + "/oauth/authorize", TokenURL: s.origin + "/oauth/token", RevokeURL: s.origin + "/oauth/revoke"}})
}

func (s *Service) withWriteApproval(ctx context.Context, scope, workspace, parent string, submit func(*userauth.Client, userauth.Credential) error) error {
	if !userauth.IsWriteScope(scope) || submit == nil {
		return userapi.ErrInvalidRequest
	}
	if s.singleUseConfirmation != nil {
		return s.withOneTimeApproval(ctx, scope, submit)
	}
	slots, ok := s.store.(writeSlots)
	if !ok {
		return userauth.ErrStoreLocked
	}
	slot, err := slots.workspaceWriteStore(workspace, parent, scope)
	if err != nil {
		return err
	}
	writer, err := s.workspaceWriter(scope)
	if err != nil {
		return err
	}
	manager := userauth.NewManager(writer, slot)
	var selected []userauth.Credential
	var offer workspaceOffer
	if store, ok := slots.(workspaceOffers); ok && s.openBrowser != nil {
		offer, err = store.beginWorkspaceOffer(ctx, workspace, parent)
		if err != nil {
			return err
		}
		defer func() {
			if offer.release != nil {
				offer.release()
			}
		}()
	}
	offered, authorizing := false, false
	grant, err := manager.WorkspaceWriteAccess(ctx, scope, func() (userauth.Credential, error) {
		if s.openBrowser == nil {
			return userauth.Credential{}, ErrWriteConsentRequired
		}
		authorizing = true
		installKey, err := s.store.EnsureInstallationKey(ctx, s.origin)
		if err != nil {
			return userauth.Credential{}, err
		}
		var optional []string
		if !offer.seen {
			optional = missingScopes(ctx, slots, workspace, parent, scope)
			offered = len(optional) > 0
		}
		flow, err := writer.BeginWorkspaceWriteAuthorization(ctx, installKey, func(ctx context.Context, proof userauth.InstallationProof) (string, error) {
			return s.store.SignInstallationProof(ctx, installKey, proof)
		}, workspace, parent, optional...)
		if err != nil {
			return userauth.Credential{}, err
		}
		defer flow.Close()
		if s.onPermissionRequest != nil {
			s.onPermissionRequest(scope, len(optional) > 0)
		}
		if err := s.openApproval(ctx, flow.URL); err != nil {
			return userauth.Credential{}, ErrBrowserUnavailable
		}
		first, others, err := flow.WaitWorkspaceSelection(ctx)
		selected = others
		return first, err
	})
	// Never hold two write-slot locks at once. Save only still-empty slots.
	if err != nil {
		discardSelection(ctx, writer, selected)
		return err
	}
	if offered && offer.remember != nil {
		offer.remember()
	}
	if err = saveSelection(ctx, writer, slots, workspace, parent, selected); err != nil {
		return err
	}
	if grant.Scope != scope || grant.TokenType != "Bearer" || grant.AccessToken == "" || grant.RefreshToken != "" {
		return userapi.ErrInvalidResponse
	}
	if offer.release != nil {
		offer.release()
		offer.release = nil
	}
	err = submit(writer, grant)
	if errors.Is(err, userauth.ErrReauthRequired) {
		if markErr := manager.RejectWorkspaceWrite(ctx, grant); markErr != nil {
			return markErr
		}
		return ErrWriteRefreshRequired
	}
	if err == nil && !authorizing && s.openBrowser != nil {
		s.renewWorkspacePeers(ctx, slots, workspace, parent, scope)
	}
	return err
}
