package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) OrgAccess(ctx context.Context, workspace, team string) (*userapi.OrgAccess, error) {
	var result *userapi.OrgAccess
	err := s.manager.WithReadSession(ctx, func(c userauth.SessionReadClient) error {
		reader := userapi.Reader{Endpoint: s.reader.Endpoint, Client: c}
		var err error
		result, err = reader.OrgAccess(ctx, workspace, team)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
