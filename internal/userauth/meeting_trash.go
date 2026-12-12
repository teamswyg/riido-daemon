package userauth

import "context"

type MeetingTrash struct {
	WorkspaceID       string `json:"workspaceId"`
	TeamID            string `json:"teamId"`
	MeetingID         string `json:"meetingId"`
	ExpectedUpdatedAt string `json:"expectedUpdatedAt"`
	Key               string `json:"idempotencyKey"`
	ExpectedUserID    string `json:"expectedUserId"`
	ParentGrantID     string `json:"parentGrantId"`
}

func (c *Client) TrashMeeting(ctx context.Context, grant Credential, q MeetingTrash) (string, error) {
	const op = "mutation CLITrashMeeting($input:CLIMeetingTrashInput!){trashCLIMeeting(input:$input)}"
	return c.submitPlanningOrWorkChange(ctx, grant, MeetingTrashScope, op, "trashCLIMeeting", q, &q.MeetingID)
}
