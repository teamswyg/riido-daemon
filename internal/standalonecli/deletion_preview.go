package standalonecli

import (
	"context"
	"net/url"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) PermanentDeletionPreview(ctx context.Context, ws, id string, page userapi.ActivityPagination, version string) (*userapi.DeletionPreview, error) {
	return s.reader.PermanentDeletionPreview(ctx, ws, id, page, version)
}

func (s *Service) PermanentDeletionCompleted(ctx context.Context, ws, id, version string) (bool, error) {
	return s.reader.PermanentDeletionCompleted(ctx, ws, id, version)
}

func (s *Service) OpenDeletionConfirmation(ctx context.Context, workspace, id, version string, interactive bool) (address string, opened bool, err error) {
	var origin string
	switch s.origin {
	case "https://monolith.api.riido.io":
		origin = "https://staging.v2.app.riido.io"
	case "https://monolith.riido.io":
		origin = "https://app.riido.io"
	default:
		return "", false, userapi.ErrInvalidRequest
	}
	params := url.Values{"workspace": {workspace}, "component": {id}, "version": {version}}
	address = origin + "/oauth/cli/permanent-deletion?" + params.Encode()
	if interactive && s.openBrowser != nil {
		return address, true, s.openBrowser(ctx, address)
	}
	return address, false, nil
}
