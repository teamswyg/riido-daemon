package userauth

import "context"

type BacklogChange struct {
	LabelIDs       *[]string      `json:"labelIds,omitempty"`
	Attributes     map[string]any `json:"attributes,omitempty"`
	AddLabelIDs    []string       `json:"addLabelIds,omitempty"`
	RemoveLabelIDs []string       `json:"removeLabelIds,omitempty"`

	Action         string  `json:"action"`
	WorkspaceID    string  `json:"workspaceId"`
	TeamID         string  `json:"teamId"`
	ExpectedUserID string  `json:"expectedUserId,omitempty"`
	ParentGrantID  string  `json:"parentGrantId,omitempty"`
	Key            string  `json:"idempotencyKey"`
	BacklogID      string  `json:"backlogId,omitempty"`
	SectionID      string  `json:"sectionId,omitempty"`
	Title          *string `json:"title,omitempty"`
	Reason         *string `json:"reason,omitempty"`
	Position       *int    `json:"position,omitempty"`
	IncludeItems   bool    `json:"includeItems,omitempty"`
}

func (c *Client) SubmitBacklogChange(ctx context.Context, grant Credential, input BacklogChange) (string, error) {
	const op = "mutation CLIBacklogChange($input:CLIBacklogChangeInput!){applyCLIBacklogChange(input:$input)}"
	expected := &input.BacklogID
	switch input.Action {
	case "CREATE", "SECTION_CREATE":
		expected = nil
	case "SECTION_MOVE", "SECTION_RENAME", "SECTION_DELETE":
		expected = &input.SectionID
	}
	return c.submitPlanningOrWorkChange(ctx, grant, PlanningManageScope, op, "applyCLIBacklogChange", input, expected)
}
