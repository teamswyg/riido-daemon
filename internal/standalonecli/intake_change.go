package standalonecli

import (
	"context"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) ChangeIntake(ctx context.Context, change userauth.IntakeChange) (string, error) {
	err := s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		reader := userapi.Reader{Endpoint: s.origin + "/graphql", Client: client}
		person, err := reader.Whoami(ctx)
		if err != nil {
			return err
		}
		if change.Action == "UPDATE" {
			item, err := reader.IntakeGet(ctx, change.TeamID, change.IntakeID, false)
			if err != nil {
				return err
			}
			if _, err = time.Parse(time.RFC3339Nano, item.UpdatedAt); err != nil {
				return userapi.ErrInvalidResponse
			}
			change.ExpectedUpdatedAt = item.UpdatedAt
		}
		change.ExpectedUserID = person.ID
		change.ParentGrantID, err = client.ReadGrantID()
		return err
	})
	if err != nil {
		return "", err
	}
	var saved string
	err = s.withWriteApproval(ctx, userauth.PlanningManageScope, change.WorkspaceID, change.ParentGrantID, func(writer *userauth.Client, grant userauth.Credential) error {
		var e error
		saved, e = writer.SubmitIntakeChange(ctx, grant, change)
		return e
	})
	return saved, err
}
