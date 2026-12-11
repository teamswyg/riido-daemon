package userauth

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"
)

type ProjectChange struct {
	WorkspaceID       string  `json:"workspaceId"`
	ExpectedUserID    string  `json:"expectedUserId,omitempty"`
	ParentGrantID     string  `json:"parentGrantId,omitempty"`
	Key               string  `json:"idempotencyKey,omitempty"`
	Action            string  `json:"action"`
	Kind              string  `json:"kind"`
	Title             *string `json:"title,omitempty"`
	ProjectID         *string `json:"projectId,omitempty"`
	ComponentID       *string `json:"componentId,omitempty"`
	ExpectedUpdatedAt string  `json:"expectedUpdatedAt,omitempty"`
	StartDate         *string `json:"startDate,omitempty"`
	EndDate           *string `json:"endDate,omitempty"`
	ClearStartDate    bool    `json:"clearStartDate,omitempty"`
	ClearEndDate      bool    `json:"clearEndDate,omitempty"`
}

func (q ProjectChange) Valid() bool {
	if (q.Kind != "project" && q.Kind != "milestone") || !threadReadID(q.WorkspaceID) || len(q.WorkspaceID) > 128 || len(q.Key) > 128 || strings.TrimSpace(q.Key) != q.Key {
		return false
	}
	if q.Title != nil && (strings.TrimSpace(*q.Title) == "" || !utf8.ValidString(*q.Title) || strings.ContainsRune(*q.Title, 0) || len(*q.Title) > 4096) {
		return false
	}
	hasDates := q.StartDate != nil || q.EndDate != nil || q.ClearStartDate || q.ClearEndDate
	switch q.Action {
	case "CREATE":
		return q.Title != nil && q.ComponentID == nil && q.ExpectedUpdatedAt == "" && !hasDates && (q.ProjectID == nil || q.Kind == "milestone" && threadReadID(*q.ProjectID) && len(*q.ProjectID) <= 128)
	case "UPDATE", "ARCHIVE", "RESTORE":
		if q.ComponentID == nil || !threadReadID(*q.ComponentID) || len(*q.ComponentID) > 128 || q.ProjectID != nil {
			return false
		}
		if _, err := time.Parse(time.RFC3339Nano, q.ExpectedUpdatedAt); err != nil {
			return false
		}
		if q.Action != "UPDATE" {
			return q.Title == nil && !hasDates
		}
		if (q.Title == nil && !hasDates) || q.Kind == "milestone" && (q.StartDate != nil || q.ClearStartDate) || q.StartDate != nil && q.ClearStartDate || q.EndDate != nil && q.ClearEndDate {
			return false
		}
		const instant = "2006-01-02T15:04:05.000Z"
		for _, d := range []*string{q.StartDate, q.EndDate} {
			if d != nil {
				t, err := time.Parse(instant, *d)
				if err != nil || t.Year() < 1 || t.Format(instant) != *d {
					return false
				}
			}
		}
		return q.StartDate == nil || q.EndDate == nil || *q.StartDate <= *q.EndDate
	}
	return false
}

func (c *Client) ChangeProject(ctx context.Context, grant Credential, q ProjectChange) (string, error) {
	if !q.Valid() || q.Key == "" || q.ExpectedUserID == "" || q.ParentGrantID == "" {
		return "", failure("UNSAFE_REQUEST")
	}
	const op = "mutation CLIChangeProject($input:CLIProjectChangeInput!){applyCLIProjectChange(input:$input)}"
	return c.submitPlanningOrWorkChange(ctx, grant, ProjectManageScope, op, "applyCLIProjectChange", q, q.ComponentID)
}
