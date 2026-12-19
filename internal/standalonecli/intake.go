package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) IntakeList(ctx context.Context, team string, page userapi.ActivityPagination, closed bool, filters userapi.IntakeFilters) (*userapi.IntakePage, error) {
	return s.reader.IntakeList(ctx, team, page, closed, filters)
}

func (s *Service) IntakeGet(ctx context.Context, team, id string, body bool) (*userapi.IntakeDetail, error) {
	return s.reader.IntakeGet(ctx, team, id, body)
}
