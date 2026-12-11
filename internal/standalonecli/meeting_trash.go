package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) TrashMeeting(ctx context.Context, q userauth.MeetingTrash) (string, error) {
	if err := s.workspaceWriteActor(ctx, &q.ExpectedUserID, &q.ParentGrantID); err != nil {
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

func (s *Service) workspaceWriteActor(ctx context.Context, userID, parentGrantID *string) error {
	return s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		r := userapi.Reader{Endpoint: s.origin + "/graphql", Client: client}
		person, err := r.Whoami(ctx)
		if err != nil {
			return err
		}
		*userID = person.ID
		*parentGrantID, err = client.ReadGrantID()
		return err
	})
}

func (s *Service) ChangeMeeting(ctx context.Context, q userauth.MeetingChange) (string, error) {
	if err := s.workspaceWriteActor(ctx, &q.ExpectedUserID, &q.ParentGrantID); err != nil {
		return "", err
	}
	var id string
	err := s.withWriteApproval(ctx, userauth.MeetingOrganizeScope, q.WorkspaceID, q.ParentGrantID, func(c *userauth.Client, g userauth.Credential) error {
		var err error
		id, err = c.ChangeMeeting(ctx, g, q)
		return err
	})
	return id, err
}

func (s *Service) ScheduleMeeting(ctx context.Context, q userauth.MeetingSchedule) (string, error) {
	if err := s.workspaceWriteActor(ctx, &q.ExpectedUserID, &q.ParentGrantID); err != nil {
		return "", err
	}
	var id string
	err := s.withWriteApproval(ctx, userauth.MeetingScheduleScope, q.WorkspaceID, q.ParentGrantID, func(c *userauth.Client, g userauth.Credential) error {
		var err error
		id, err = c.ScheduleMeeting(ctx, g, q)
		return err
	})
	return id, err
}

func (s *Service) EditMeeting(ctx context.Context, q userauth.MeetingEdit) (string, error) {
	if err := s.workspaceWriteActor(ctx, &q.ExpectedUserID, &q.ParentGrantID); err != nil {
		return "", err
	}
	var id string
	err := s.withWriteApproval(ctx, userauth.MeetingEditScope, q.WorkspaceID, q.ParentGrantID, func(c *userauth.Client, g userauth.Credential) error {
		var err error
		id, err = c.EditMeeting(ctx, g, q)
		return err
	})
	return id, err
}
