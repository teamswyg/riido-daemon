package userauth

import "context"

type SubscriptionChange struct {
	WorkspaceID    string `json:"workspaceId"`
	TeamID         string `json:"teamId"`
	Kind           string `json:"kind"`
	TargetID       string `json:"targetId"`
	Subscribed     bool   `json:"subscribed"`
	ExpectedUserID string `json:"expectedUserId"`
	ParentGrantID  string `json:"parentGrantId"`
}

func (c *Client) SetSubscription(ctx context.Context, g Credential, q SubscriptionChange) error {
	if !threadReadID(q.WorkspaceID) || !threadReadID(q.TeamID) || !threadReadID(q.TargetID) || q.ExpectedUserID == "" || q.ParentGrantID == "" || (q.Kind != "work" && q.Kind != "meeting" && q.Kind != "comment") {
		return failure("UNSAFE_REQUEST")
	}
	const op = "mutation CLISetSubscription($input:CLISubscriptionChangeInput!){setCLINotificationSubscription(input:$input)}"
	id, err := c.submitPlanningOrWorkChange(ctx, g, NotificationManageScope, op, "setCLINotificationSubscription", q)
	if err == nil && id != q.TargetID {
		return failure("WORK_CHANGE_UNCONFIRMED")
	}
	return err
}
