package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) WorkTemplates(ctx context.Context, q userapi.WorkTemplatesRequest) ([]userapi.WorkTemplate, error) {
	return s.reader.WorkTemplates(ctx, q)
}
