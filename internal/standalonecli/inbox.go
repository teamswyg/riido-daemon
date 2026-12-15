package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) Inbox(ctx context.Context, q userapi.InboxRequest) (userapi.InboxPage, error) {
	page, err := s.reader.Inbox(ctx, q)
	if err != nil {
		return page, err
	}
	var origin string
	switch s.origin {
	case "https://monolith.api.riido.io":
		origin = "https://staging.v2.app.riido.io"
	case "https://monolith.riido.io":
		origin = "https://app.riido.io"
	}
	for i, n := range page.Items {
		if n.WorkPath != nil && origin != "" {
			link := origin + *n.WorkPath
			page.Items[i].WorkPath = &link
		}
	}
	return page, nil
}

func (s *Service) MarkInboxRead(ctx context.Context, workspace, id string) (string, error) {
	q := userauth.InboxChange{WorkspaceID: workspace, NotificationID: id}
	if err := s.workspaceWriteActor(ctx, &q.ExpectedUserID, &q.ParentGrantID); err != nil {
		return "", err
	}
	var result string
	err := s.withWriteApproval(ctx, userauth.NotificationManageScope, workspace, q.ParentGrantID, func(c *userauth.Client, g userauth.Credential) error {
		var err error
		result, err = c.MarkInboxRead(ctx, g, q)
		return err
	})
	return result, err
}
