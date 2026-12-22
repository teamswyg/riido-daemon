package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) Subscription(ctx context.Context, t userapi.SubscriptionTarget, desired *bool) (bool, error) {
	if !t.Valid() {
		return false, userapi.ErrInvalidRequest
	}
	if desired == nil {
		return s.reader.Subscription(ctx, t)
	}
	q := userauth.SubscriptionChange{WorkspaceID: t.Workspace, TeamID: t.Team, Kind: t.Kind, TargetID: t.ID, Subscribed: *desired}
	if err := s.workspaceWriteActor(ctx, &q.ExpectedUserID, &q.ParentGrantID); err != nil {
		return false, err
	}
	err := s.withWriteApproval(ctx, userauth.NotificationManageScope, t.Workspace, q.ParentGrantID, func(c *userauth.Client, g userauth.Credential) error { return c.SetSubscription(ctx, g, q) })
	return *desired, err
}
