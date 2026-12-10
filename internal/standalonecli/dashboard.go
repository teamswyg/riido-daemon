package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) Dashboard(ctx context.Context, q userapi.DashboardRequest) (*userapi.Dashboard, error) {
	return s.reader.Dashboard(ctx, q)
}
