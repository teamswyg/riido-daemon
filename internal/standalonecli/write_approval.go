package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// Every operation gets its own browser approval and transient grant.
func (s *Service) withWriteApproval(ctx context.Context, scope string, submit func(*userauth.Client, userauth.Credential) error) error {
	if !userauth.IsWriteScope(scope) || submit == nil {
		return userapi.ErrInvalidRequest
	}
	if s.openBrowser == nil {
		return ErrBrowserUnavailable
	}
	installKey, err := s.store.EnsureInstallationKey(ctx, s.origin)
	if err != nil {
		return err
	}
	writer, err := userauth.NewClient(userauth.Config{ClientID: "riido-cli", Resource: s.origin, Scopes: []string{scope}, HTTPClient: s.httpClient, Endpoints: userauth.Endpoints{AuthorizeURL: s.origin + "/oauth/authorize", TokenURL: s.origin + "/oauth/token", RevokeURL: s.origin + "/oauth/revoke"}})
	if err != nil {
		return err
	}
	flow, err := writer.BeginInstallationAuthorization(ctx, installKey, func(ctx context.Context, proof userauth.InstallationProof) (string, error) {
		return s.store.SignInstallationProof(ctx, installKey, proof)
	})
	if err != nil {
		return err
	}
	defer flow.Close()
	if err := s.openBrowser(ctx, flow.URL); err != nil {
		return ErrBrowserUnavailable
	}
	grant, err := flow.Wait(ctx)
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := cleanupContext(ctx)
		defer cancel()
		_ = writer.Revoke(cleanup, grant.AccessToken)
	}()
	if grant.Scope != scope || grant.TokenType != "Bearer" || grant.AccessToken == "" || grant.RefreshToken != "" {
		return userapi.ErrInvalidResponse
	}
	return submit(writer, grant)
}
