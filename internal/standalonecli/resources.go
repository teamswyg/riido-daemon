package standalonecli

import (
	"context"
	"io"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) Resources(ctx context.Context, id, teamID string, workspace ...string) (*userapi.Resources, error) {
	if id == "" || (teamID == "" && len(workspace) == 0) {
		return nil, userapi.ErrInvalidResponse
	}
	return readWorkReference(ctx, s, id, teamID, workspace, true, func(r userapi.Reader, id, team string) (*userapi.Resources, error) { return r.Resources(ctx, id, team) })
}

func (s *Service) DownloadAttachment(ctx context.Context, work, team, workspace, fileID string, dest io.Writer) (userapi.Attachment, error) {
	return readWorkReference(ctx, s, work, team, []string{workspace}, true, func(r userapi.Reader, id, teamID string) (userapi.Attachment, error) {
		return r.DownloadAttachment(ctx, id, teamID, fileID, dest)
	})
}

func (s *Service) AttachmentPreview(ctx context.Context, work, team, workspace, fileID, version string) (userapi.AttachmentPreview, error) {
	return readWorkReference(ctx, s, work, team, []string{workspace}, true, func(r userapi.Reader, id, teamID string) (userapi.AttachmentPreview, error) {
		return r.AttachmentPreview(ctx, id, teamID, fileID, version)
	})
}
