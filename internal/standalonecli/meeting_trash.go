package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) TrashMeeting(ctx context.Context, q userauth.MeetingTrash) (string, error) {
	if err := s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		r := userapi.Reader{Endpoint: s.origin + "/graphql", Client: client}
		person, err := r.Whoami(ctx)
		if err != nil {
			return err
		}
		q.ExpectedUserID = person.ID
		q.ParentGrantID, err = client.ReadGrantID()
		return err
	}); err != nil {
		return "", err
	}
	var id string
	err := s.withWriteApproval(ctx, userauth.MeetingTrashScope, q.WorkspaceID, q.ParentGrantID, func(c *userauth.Client, g userauth.Credential) error {
		var err error
		id, err = c.TrashMeeting(ctx, g, q)
		return err
	})
	return id, err
}
