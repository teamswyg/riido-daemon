package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) DocumentBody(ctx context.Context, team, kind, id string, representation ...string) (userapi.DocumentBody, error) {
	return s.reader.DocumentBody(ctx, team, kind, id, representation...)
}

func (s *Service) DocumentHistory(ctx context.Context, q userapi.DocumentHistoryRequest) (userapi.DocumentHistoryPage, error) {
	return s.reader.DocumentHistory(ctx, q)
}

func (s *Service) ChangeDocument(ctx context.Context, q userauth.DocumentChange) (string, error) {
	if err := s.workspaceWriteActor(ctx, &q.ExpectedUserID, &q.ParentGrantID); err != nil {
		return "", err
	}
	var id string
	err := s.withWriteApproval(ctx, q.Scope(), q.WorkspaceID, q.ParentGrantID, func(c *userauth.Client, g userauth.Credential) error {
		var err error
		id, err = c.ChangeDocument(ctx, g, q)
		return err
	})
	return id, err
}
