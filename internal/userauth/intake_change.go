package userauth

import "context"

type IntakeChange struct {
	Attributes map[string]any `json:"attributes,omitempty"`
	ReviewID   string         `json:"reviewId,omitempty"`

	Urgent            string   `json:"urgent,omitempty"`
	LabelIDs          []string `json:"labelIds,omitempty"`
	Action            string   `json:"action"`
	WorkspaceID       string   `json:"workspaceId"`
	TeamID            string   `json:"teamId"`
	IntakeID          string   `json:"intakeId,omitempty"`
	Title             *string  `json:"title,omitempty"`
	Content           *string  `json:"content,omitempty"`
	Reason            *string  `json:"reason,omitempty"`
	Destination       string   `json:"destination,omitempty"`
	BacklogSectionID  string   `json:"backlogSectionId,omitempty"`
	StatusID          string   `json:"statusId,omitempty"`
	Key               string   `json:"idempotencyKey"`
	ExpectedUserID    string   `json:"expectedUserId,omitempty"`
	ExpectedUpdatedAt string   `json:"expectedUpdatedAt,omitempty"`
	ParentGrantID     string   `json:"parentGrantId,omitempty"`
}

func (c *Client) SubmitIntakeChange(ctx context.Context, grant Credential, input IntakeChange) (string, error) {
	const operation = "mutation CLIIntakeChange($input:CLIIntakeChangeInput!){applyCLIIntakeChange(input:$input)}"
	expected := &input.IntakeID
	if input.Action == "CREATE" || input.Action == "APPROVE" {
		// Approval returns the resulting task or backlog item.
		expected = nil
	}
	return c.submitPlanningOrWorkChange(ctx, grant, PlanningManageScope, operation, "applyCLIIntakeChange", input, expected)
}
