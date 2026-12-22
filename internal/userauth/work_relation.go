package userauth

import "context"

type WorkRelationChange struct {
	Action          string `json:"action"`
	Category        string `json:"category"`
	WorkspaceID     string `json:"workspaceId"`
	TeamID          string `json:"teamId"`
	TargetTeamID    string `json:"targetTeamId"`
	SourceID        string `json:"sourceId"`
	TargetID        string `json:"targetId"`
	SourceUpdatedAt string `json:"sourceUpdatedAt"`
	TargetUpdatedAt string `json:"targetUpdatedAt"`
	ExpectedUserID  string `json:"expectedUserId"`
	ParentGrantID   string `json:"parentGrantId"`
	Key             string `json:"idempotencyKey"`
}

func (c *Client) SubmitWorkRelation(ctx context.Context, grant Credential, q WorkRelationChange) (string, error) {
	const op = "mutation CLIWorkRelation($input:CLIWorkRelationInput!){applyCLIWorkRelation(input:$input)}"
	return c.submitPlanningOrWorkChange(ctx, grant, WorkRelationsScope, op, "applyCLIWorkRelation", q, &q.SourceID)
}
