package standalonecli

import (
	"context"
	"net/url"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) PermanentDeletionPreview(ctx context.Context, ws, id string, page userapi.ActivityPagination, version string) (*userapi.DeletionPreview, error) {
	return s.reader.PermanentDeletionPreview(ctx, ws, id, page, version)
}

func (s *Service) TrashWorkKeyPreview(ctx context.Context, ws, key string, page userapi.ActivityPagination, version string) (*userapi.DeletionPreview, error) {
	return s.reader.TrashWorkKeyPreview(ctx, ws, key, page, version)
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

// DeletionReviewURL contains no authorization. An agent can only hand the
// user a fixed web URL for a pinned preview. The browser loads it as the
// signed-in person and checks the full impact before an explicit decision.
func DeletionReviewURL(origin string, t TerminalTarget) (string, error) {
	web, err := (&Service{origin: origin}).confirmationOrigin()
	if err != nil || !userapi.ValidThreadReadID(t.Component) || len(t.Version) != 64 || strings.Trim(t.Version, "0123456789abcdef") != "" {
		return "", userapi.ErrInvalidRequest
	}
	q := url.Values{"component": {t.Component}, "version": {t.Version}}
	switch t.Action {
	case "trash-delete":
		if !userapi.ValidThreadReadID(t.Workspace) {
			return "", userapi.ErrInvalidRequest
		}
		q.Set("workspace", t.Workspace)
	case "attachment-delete":
		if !userapi.ValidThreadReadID(t.Team) || !userapi.ValidThreadReadID(t.File) {
			return "", userapi.ErrInvalidRequest
		}
		q.Set("team", t.Team)
		q.Set("file", t.File)
	default:
		return "", userapi.ErrInvalidRequest
	}
	return web + "/oauth/cli/permanent-deletion?" + q.Encode(), nil
}
