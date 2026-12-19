package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) SprintList(ctx context.Context, team string, p userapi.ActivityPagination) (*userapi.SprintPage, error) {
	return s.reader.SprintList(ctx, team, p)
}

func (s *Service) SprintGet(ctx context.Context, team, id string) (*userapi.Sprint, error) {
	return s.reader.SprintGet(ctx, team, id)
}

func (s *Service) PreviewSprint(ctx context.Context, workspace, team string) (*userapi.SprintPreview, error) {
	return s.reader.PreviewSprint(ctx, workspace, team)
}
