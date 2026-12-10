package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) WorkReceipt(ctx context.Context, workspace, team, key string) (userapi.WorkReceipt, error) {
	return s.reader.WorkReceipt(ctx, workspace, team, key)
}
