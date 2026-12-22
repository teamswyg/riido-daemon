package standalonecli

import (
	"context"
	"net/url"

	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// The one-use mode is opt-in. Never save its credential or modify a previously
// approved workspace grant.
func (s *Service) WithOneTimeConfirmation(confirm func() error) *Service {
	clone := *s
	clone.singleUseConfirmation = confirm
	return &clone
}

func (s *Service) withOneTimeApproval(ctx context.Context, scope string, submit func(*userauth.Client, userauth.Credential) error) error {
	action := map[string]string{userauth.CommentWriteScope: "comment-once", userauth.SessionWriteScope: "session-once"}[scope]
	if action == "" || s.openBrowser == nil || s.singleUseConfirmation == nil {
		return ErrWriteConsentRequired
	}
	writer, err := userauth.NewClient(userauth.Config{ClientID: "riido-cli", Resource: s.origin, Scopes: []string{scope}, HTTPClient: s.httpClient, Endpoints: userauth.Endpoints{AuthorizeURL: s.origin + "/oauth/authorize", TokenURL: s.origin + "/oauth/token", RevokeURL: s.origin + "/oauth/revoke"}})
	if err != nil {
		return err
	}
	key, err := s.store.EnsureInstallationKey(ctx, s.origin)
	if err != nil {
		return err
	}
	flow, err := writer.BeginInstallationAuthorization(ctx, key, func(ctx context.Context, p userauth.InstallationProof) (string, error) {
		return s.store.SignInstallationProof(ctx, key, p)
	})
	if err != nil {
		return err
	}
	defer flow.Close()
	u, err := url.Parse(flow.URL)
	if err != nil || u.Query().Get("installation_intent") == "" {
		return ErrDecisionFailed
	}
	var result approvalCode
	terminal, err := s.tryDecision(ctx, TerminalTarget{Action: action, Request: u.Query().Get("installation_intent")}, s.singleUseConfirmation, &result)
	if err != nil {
		return err
	}
	var grant userauth.Credential
	if terminal {
		grant, err = flow.CompleteOneTimeApproval(ctx, result.Code, result.State)
	} else {
		if err = s.openApproval(ctx, flow.URL); err != nil {
			return ErrBrowserUnavailable
		}
		grant, err = flow.Wait(ctx)
	}
	if err != nil {
		return err
	}
	if grant.Scope != scope || grant.RefreshToken != "" || grant.AccessToken == "" {
		return ErrDecisionFailed
	}
	return submit(writer, grant)
}
