package standalonecli

import (
	"context"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type CommentResult struct {
	WorkID    string `json:"work_id"`
	TeamID    string `json:"team_id"`
	AccountID string `json:"account_id"`
	Key       string `json:"idempotency_key"`
	DryRun    bool   `json:"dry_run"`
	CommentID string `json:"comment_id,omitempty"`
}

func (s *Service) AddComment(ctx context.Context, work, team, workspace, body, key string, dryRun bool) (CommentResult, error) {
	var result CommentResult
	if strings.TrimSpace(body) == "" || len(body) > 128<<10 || key == "" || strings.TrimSpace(key) != key || len(key) > 128 {
		return result, userapi.ErrInvalidRequest
	}
	ref, bad := contextcli.ParseWorkRef(work)
	if bad != nil {
		return result, userapi.ErrInvalidRequest
	}
	err := s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		reader := userapi.Reader{Endpoint: s.origin + "/graphql", Client: client}
		person, err := reader.Whoami(ctx)
		if err != nil {
			return err
		}
		if ref.Kind == contextcli.WorkRefKey {
			target, err := reader.ResolveWorkReference(ctx, userapi.WorkReferenceRequest{Reference: ref.Value, TeamID: team, WorkspaceID: workspace})
			if err != nil {
				return err
			}
			if target.TeamID == nil {
				return userapi.ErrInvalidRequest
			}
			work, team = target.ID, *target.TeamID
		}
		target, err := reader.Work(ctx, work, team)
		if err != nil {
			return err
		}
		if target.ID != work || (target.ComponentType != "task" && target.ComponentType != "subtask") {
			return userapi.ErrInvalidRequest
		}
		result = CommentResult{AccountID: person.ID, TeamID: team, WorkID: work, Key: key, DryRun: dryRun}
		return nil
	})
	if err != nil {
		return CommentResult{}, err
	}
	if dryRun {
		return result, nil
	}
	if s.openBrowser == nil {
		return CommentResult{}, ErrBrowserUnavailable
	}
	installKey, err := s.store.EnsureInstallationKey(ctx, s.origin)
	if err != nil {
		return CommentResult{}, err
	}
	writer, err := userauth.NewClient(userauth.Config{ClientID: "riido-cli", Resource: s.origin, Scopes: []string{userauth.CommentWriteScope}, HTTPClient: s.httpClient, Endpoints: userauth.Endpoints{AuthorizeURL: s.origin + "/oauth/authorize", TokenURL: s.origin + "/oauth/token", RevokeURL: s.origin + "/oauth/revoke"}})
	if err != nil {
		return CommentResult{}, err
	}
	flow, err := writer.BeginInstallationAuthorization(ctx, installKey, func(ctx context.Context, proof userauth.InstallationProof) (string, error) {
		return s.store.SignInstallationProof(ctx, installKey, proof)
	})
	if err != nil {
		return CommentResult{}, err
	}
	defer flow.Close()
	if err := s.openBrowser(ctx, flow.URL); err != nil {
		return CommentResult{}, ErrBrowserUnavailable
	}
	grant, err := flow.Wait(ctx)
	if err != nil {
		return CommentResult{}, err
	}
	defer func() {
		cleanup, cancel := cleanupContext(ctx)
		defer cancel()
		_ = writer.Revoke(cleanup, grant.AccessToken)
	}()
	result.CommentID, err = writer.SubmitComment(ctx, grant, userauth.CommentWrite{ComponentID: work, TeamID: team, ExpectedUserID: result.AccountID, Body: body, Key: key})
	if err != nil {
		return CommentResult{}, err
	}
	return result, nil
}
