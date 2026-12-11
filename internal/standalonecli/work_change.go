package standalonecli

import (
	"context"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) ChangeWork(ctx context.Context, action, workspace, team, key string, targetRef, parentRef userapi.WorkReferenceRequest, fields userauth.WorkFields) (string, error) {
	change := userauth.WorkChange{WorkFields: fields, Action: action, WorkspaceID: workspace, TeamID: team, Key: key}
	err := s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		reader := userapi.Reader{Endpoint: s.origin + "/graphql", Client: client}
		person, err := reader.Whoami(ctx)
		if err != nil {
			return err
		}
		resolve := func(ref userapi.WorkReferenceRequest, version bool) (userapi.ResolvedWorkReference, error) {
			ref.WorkspaceID, ref.TeamID, ref.LocatorVersion, ref.IncludeVersion = workspace, team, 2, version
			item, err := reader.ResolveWorkReference(ctx, ref)
			if err == nil && (item.TeamID == nil || *item.TeamID != team || item.ComponentType != "task" && item.ComponentType != "subtask") {
				return userapi.ResolvedWorkReference{}, userapi.ErrInvalidRequest
			}
			return item, err
		}
		if action != "CREATE" {
			target, err := resolve(targetRef, true)
			if err != nil {
				return err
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
		if parentRef.Reference != "" {
			item, err := resolve(parentRef, false)
			if err != nil {
				return err
			}
			if item.ID == change.ComponentID {
				return userapi.ErrInvalidRequest
			}
			change.ParentTaskID = &item.ID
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
