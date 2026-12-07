package standalonecli

import (
	"context"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) ChangeWork(ctx context.Context, action, reference, workspace, team, key string, fields userauth.WorkFields) (string, error) {
	change := userauth.WorkChange{WorkFields: fields, Action: action, WorkspaceID: workspace, TeamID: team, Key: key}
	err := s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		reader := userapi.Reader{Endpoint: s.origin + "/graphql", Client: client}
		person, err := reader.Whoami(ctx)
		if err != nil {
			return err
		}
		if action != "CREATE" {
			target, err := reader.ResolveWorkReference(ctx, userapi.WorkReferenceRequest{Reference: reference, WorkspaceID: workspace, TeamID: team, LocatorVersion: 2, IncludeVersion: true})
			if err != nil {
				return err
			}
			if target.TeamID == nil || *target.TeamID != team || (target.ComponentType != "task" && target.ComponentType != "subtask") {
				return userapi.ErrInvalidRequest
			}
			if _, err := time.Parse(time.RFC3339Nano, target.UpdatedAt); err != nil {
				return userapi.ErrInvalidResponse
			}
			change.ComponentID, change.ExpectedUpdatedAt = target.ID, target.UpdatedAt
			if fields.Description != nil && action == "UPDATE" {
				change.ExpectedBodyRevision, err = reader.WorkBodyRevision(ctx, team, target.ID)
				if err != nil {
					return err
				}
			}
		}
		change.ExpectedUserID = person.ID
		change.ParentGrantID, err = client.ReadGrantID()
		return err
	})
	if err != nil {
		return "", err
	}
	var savedID string
	err = s.withWriteApproval(ctx, change.Scope(), workspace, change.ParentGrantID, func(writer *userauth.Client, grant userauth.Credential) error {
		var e error
		savedID, e = writer.SubmitWorkChange(ctx, grant, change)
		return e
	})
	return savedID, err
}
