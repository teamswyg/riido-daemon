package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) ChangeProject(ctx context.Context, q userauth.ProjectChange) (string, error) {
	if err := s.workspaceWriteActor(ctx, &q.ExpectedUserID, &q.ParentGrantID); err != nil {
		return "", err
	}
	return s.submitProjectChange(ctx, q)
}

func (s *Service) MoveWork(ctx context.Context, workspace, key string, ref userapi.WorkReferenceRequest, move userauth.ProjectMove) (string, error) {
	q := userauth.ProjectChange{Action: "MOVE", Kind: "task", WorkspaceID: workspace, Key: key, Move: &move}
	err := s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		reader := userapi.Reader{Endpoint: s.origin + "/graphql", Client: client}
		person, err := reader.Whoami(ctx)
		if err != nil {
			return err
		}
		target, err := resolveWorkChangeTarget(ctx, reader, ref, workspace, move.TeamID, true)
		if err != nil {
			return err
		}
		q.ComponentID, q.ExpectedUpdatedAt, q.ExpectedUserID = &target.ID, target.UpdatedAt, person.ID
		q.ParentGrantID, err = client.ReadGrantID()
		return err
	})
	if err != nil {
		return "", err
	}
	return s.submitProjectChange(ctx, q)
}

func (s *Service) submitProjectChange(ctx context.Context, q userauth.ProjectChange) (string, error) {
	var id string
	err := s.withWriteApproval(ctx, userauth.ProjectManageScope, q.WorkspaceID, q.ParentGrantID, func(c *userauth.Client, g userauth.Credential) error {
		var err error
		id, err = c.ChangeProject(ctx, g, q)
		return err
	})
	return id, err
}

// MoveDestination resolves a workspace-owned destination independently of the
// source task URL, with the same authenticated client and workspace.
func (s *Service) MoveDestination(ctx context.Context, workspace, id string) (userapi.WorkV2, error) {
	target := *s
	target.workURL = nil
	return target.WorkV2(ctx, userapi.WorkReferenceRequest{WorkspaceID: workspace, Reference: id, LocatorVersion: 2})
}
