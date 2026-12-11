package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) ChangeBacklog(ctx context.Context, change userauth.BacklogChange) (string, error) {
	err := s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		r := userapi.Reader{Endpoint: s.origin + "/graphql", Client: client}
		user, err := r.Whoami(ctx)
		if err != nil {
			return err
		}
		change.ExpectedUserID = user.ID
		change.ParentGrantID, err = client.ReadGrantID()
		return err
	})
	if err != nil {
		return "", err
	}
	var saved string
	err = s.withWriteApproval(ctx, userauth.PlanningManageScope, change.WorkspaceID, change.ParentGrantID, func(c *userauth.Client, g userauth.Credential) error {
		var err error
		saved, err = c.SubmitBacklogChange(ctx, g, change)
		return err
	})
	return saved, err
}
