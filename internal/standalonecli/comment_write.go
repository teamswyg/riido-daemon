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
	var parent string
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
			work, team, workspace = target.ID, *target.TeamID, target.WorkspaceID
		}
		target, err := reader.Work(ctx, work, team)
		if err != nil {
			return err
		}
		if target.ID != work || (target.ComponentType != "task" && target.ComponentType != "subtask") {
			return userapi.ErrInvalidRequest
		}
		if !dryRun {
			if target.WorkspaceID != "" && workspace != "" && target.WorkspaceID != workspace {
				return userapi.ErrInvalidResponse
			}
			if target.WorkspaceID != "" {
				workspace = target.WorkspaceID
			}
			if workspace == "" {
				owner, e := reader.ResolveWorkReference(ctx, userapi.WorkReferenceRequest{Reference: target.KeyNumber, TeamID: team})
				if e != nil {
					return e
				}
				if owner.ID != work || owner.TeamID == nil || *owner.TeamID != team {
					return userapi.ErrInvalidResponse
				}
				workspace = owner.WorkspaceID
			}
			parent, err = client.ReadGrantID()
			if err != nil {
				return err
			}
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
	err = s.withWriteApproval(ctx, userauth.CommentWriteScope, workspace, parent, func(writer *userauth.Client, grant userauth.Credential) error {
		var err error
		result.CommentID, err = writer.SubmitComment(ctx, grant, userauth.CommentWrite{ComponentID: work, TeamID: team, ExpectedUserID: result.AccountID, Body: body, Key: key})
		return err
	})
	if err != nil {
		return CommentResult{}, err
	}
	return result, nil
}
