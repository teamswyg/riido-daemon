package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) Branch(ctx context.Context, q userapi.WorkReferenceRequest) (string, error) {
	if q.LocatorVersion == 2 {
		return readWorkspaceLocator(ctx, s, q, func(r userapi.Reader, loc userapi.WorkLocator) (string, error) {
			return r.Branch(ctx, loc.ID, loc.TeamID, &loc.WorkspaceID, 2)
		})
	}
	return readWorkReference(ctx, s, q.Reference, q.TeamID, []string{q.WorkspaceID}, true, func(r userapi.Reader, id, team string) (string, error) {
		return r.Branch(ctx, id, &team, nil, 1)
	})
}
