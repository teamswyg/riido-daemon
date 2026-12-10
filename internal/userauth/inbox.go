package userauth

import "context"

type InboxChange struct {
	WorkspaceID    string `json:"workspaceId"`
	NotificationID string `json:"notificationId"`
	ExpectedUserID string `json:"expectedUserId"`
	ParentGrantID  string `json:"parentGrantId"`
}

func (c *Client) MarkInboxRead(ctx context.Context, g Credential, q InboxChange) (string, error) {
	if !threadReadID(q.WorkspaceID) || !threadReadID(q.NotificationID) || q.ExpectedUserID == "" || q.ParentGrantID == "" {
		return "", failure("UNSAFE_REQUEST")
	}
	const op = "mutation CLIMarkInboxRead($input:CLINotificationChangeInput!){markCLIInboxRead(input:$input)}"
	id, err := c.submitPlanningOrWorkChange(ctx, g, NotificationManageScope, op, "markCLIInboxRead", q)
	if err == nil && id != q.NotificationID {
		return "", failure("WORK_CHANGE_UNCONFIRMED")
	}
	return id, err
}
