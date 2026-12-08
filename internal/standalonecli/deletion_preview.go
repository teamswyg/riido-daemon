package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) PermanentDeletionPreview(ctx context.Context, ws, id string, page userapi.ActivityPagination, version string) (*userapi.DeletionPreview, error) {
	return s.reader.PermanentDeletionPreview(ctx, ws, id, page, version)
}
