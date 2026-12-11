package userauth

import (
	"context"
	"strings"
	"unicode/utf8"
)

type ProjectChange struct {
	WorkspaceID    string  `json:"workspaceId"`
	ExpectedUserID string  `json:"expectedUserId,omitempty"`
	ParentGrantID  string  `json:"parentGrantId,omitempty"`
	Key            string  `json:"idempotencyKey,omitempty"`
	Action         string  `json:"action"`
	Kind           string  `json:"kind"`
	Title          string  `json:"title"`
	ProjectID      *string `json:"projectId,omitempty"`
}

func (q ProjectChange) Valid() bool {
	return q.Action == "CREATE" && (q.Kind == "project" || q.Kind == "milestone") &&
		(q.ProjectID == nil || q.Kind == "milestone" && threadReadID(*q.ProjectID) && len(*q.ProjectID) <= 128) &&
		threadReadID(q.WorkspaceID) && len(q.WorkspaceID) <= 128 && len(q.Key) <= 128 && strings.TrimSpace(q.Key) == q.Key &&
		strings.TrimSpace(q.Title) != "" && utf8.ValidString(q.Title) && !strings.ContainsRune(q.Title, 0) && len(q.Title) <= 4096
}

func (c *Client) ChangeProject(ctx context.Context, grant Credential, q ProjectChange) (string, error) {
	if !q.Valid() || q.Key == "" || q.ExpectedUserID == "" || q.ParentGrantID == "" {
		return "", failure("UNSAFE_REQUEST")
	}
	const op = "mutation CLIChangeProject($input:CLIProjectChangeInput!){applyCLIProjectChange(input:$input)}"
	return c.submitPlanningOrWorkChange(ctx, grant, ProjectManageScope, op, "applyCLIProjectChange", q, nil)
}
