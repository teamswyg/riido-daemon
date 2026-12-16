package userauth

import "context"

type SprintChange struct {
	Action         string  `json:"action"`
	WorkspaceID    string  `json:"workspaceId"`
	TeamID         string  `json:"teamId"`
	ExpectedUserID string  `json:"expectedUserId,omitempty"`
	ParentGrantID  string  `json:"parentGrantId,omitempty"`
	Key            string  `json:"idempotencyKey"`
	SprintID       string  `json:"sprintId,omitempty"`
	WorkID         string  `json:"workId,omitempty"`
	Title          *string `json:"title,omitempty"`
	Description    *string `json:"description,omitempty"`
}

func (c *Client) SubmitSprintChange(ctx context.Context, grant Credential, input SprintChange) (string, error) {
	const op = "mutation CLISprintChange($input:CLISprintChangeInput!){applyCLISprintChange(input:$input)}"
	expected := &input.SprintID
	if input.Action == "CREATE" {
		expected = nil
	}
	return c.submitPlanningOrWorkChange(ctx, grant, PlanningManageScope, op, "applyCLISprintChange", input, expected)
}
