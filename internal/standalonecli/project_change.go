package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) ChangeProject(ctx context.Context, q userauth.ProjectChange) (string, error) {
	if err := s.workspaceWriteActor(ctx, &q.ExpectedUserID, &q.ParentGrantID); err != nil {
		return "", err
	}
	var id string
	err := s.withWriteApproval(ctx, userauth.ProjectManageScope, q.WorkspaceID, q.ParentGrantID, func(c *userauth.Client, g userauth.Credential) error {
		var err error
		id, err = c.ChangeProject(ctx, g, q)
		return err
	})
	return id, err
}
