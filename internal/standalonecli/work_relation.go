package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) ChangeWorkRelation(ctx context.Context, q userauth.WorkRelationChange, sourceRef, targetRef userapi.WorkReferenceRequest) (string, error) {
	err := s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		reader := userapi.Reader{Endpoint: s.origin + "/graphql", Client: client}
		person, err := reader.Whoami(ctx)
		if err != nil {
			return err
		}
		source, err := resolveWorkChangeTarget(ctx, reader, sourceRef, q.WorkspaceID, q.TeamID, true)
		if err != nil {
			return err
		}
		target, err := resolveWorkChangeTarget(ctx, reader, targetRef, q.WorkspaceID, q.TargetTeamID, true)
		if err != nil {
			return err
		}
		if source.ID == target.ID {
			return userapi.ErrInvalidRequest
		}
		q.SourceID, q.SourceUpdatedAt = source.ID, source.UpdatedAt
		q.TargetID, q.TargetUpdatedAt = target.ID, target.UpdatedAt
		q.ExpectedUserID = person.ID
		q.ParentGrantID, err = client.ReadGrantID()
		return err
	})
	if err != nil {
		return "", err
	}
	var saved string
	err = s.withWriteApproval(ctx, userauth.WorkRelationsScope, q.WorkspaceID, q.ParentGrantID, func(client *userauth.Client, grant userauth.Credential) error {
		var err error
		saved, err = client.SubmitWorkRelation(ctx, grant, q)
		return err
	})
	return saved, err
}
