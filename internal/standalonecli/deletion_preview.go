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
	return s.openDeletionURL(ctx, url.Values{"workspace": {workspace}, "component": {id}, "version": {version}}, interactive)
}

func (s *Service) OpenAttachmentDeletion(ctx context.Context, p userapi.AttachmentPreview, interactive bool) (string, bool, error) {
	return s.openDeletionURL(ctx, url.Values{"team": {p.Team}, "component": {p.Work}, "file": {p.ID}, "version": {p.Version}}, interactive)
}

func (s *Service) openDeletionURL(ctx context.Context, params url.Values, interactive bool) (address string, opened bool, err error) {
	origin, err := s.confirmationOrigin()
	if err != nil {
		return "", false, err
	}
	address = origin + "/oauth/cli/permanent-deletion?" + params.Encode()
	if interactive && s.openBrowser != nil {
		return address, true, s.openDecision(ctx, address)
	}
	return address, false, nil
}

func (s *Service) confirmationOrigin() (string, error) {
	var origin string
	switch s.origin {
	case "https://monolith.api.riido.io":
		origin = "https://staging.v2.app.riido.io"
	case "https://monolith.riido.io":
		origin = "https://app.riido.io"
	default:
		return "", userapi.ErrInvalidRequest
	}

	return origin, nil
}
