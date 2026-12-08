package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) BacklogSections(ctx context.Context, team string) ([]userapi.BacklogSection, error) {
	return s.reader.BacklogSections(ctx, team)
}
