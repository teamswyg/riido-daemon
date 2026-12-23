package userauth

import (
	"context"
	"net/url"
	"strings"
)

type MeetingChange struct {
	Destination    map[string]any `json:"destination,omitempty"`
	WorkspaceID    string         `json:"workspaceId"`
	TeamID         string         `json:"teamId"`
	MeetingID      string         `json:"meetingId"`
	Action         string         `json:"action"`
	TargetID       string         `json:"targetId,omitempty"`
	URL            *string        `json:"url,omitempty"`
	Name           *string        `json:"name,omitempty"`
	Description    *string        `json:"description,omitempty"`
	Title          *string        `json:"title,omitempty"`
	Key            string         `json:"idempotencyKey,omitempty"`
	ExpectedUserID string         `json:"expectedUserId,omitempty"`
	ParentGrantID  string         `json:"parentGrantId,omitempty"`
}

func (q MeetingChange) Valid() bool {
	if !threadReadID(q.WorkspaceID) || !threadReadID(q.TeamID) || !threadReadID(q.MeetingID) || len(q.Key) > 128 || strings.TrimSpace(q.Key) != q.Key {
		return false
	}
	if q.URL != nil {
		u, err := url.Parse(*q.URL)
		if err != nil || len(*q.URL) > MaxChangeBytes || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return false
		}
	}
	if q.Name != nil && len(*q.Name) > MaxChangeBytes || q.Description != nil && len(*q.Description) > MaxChangeBytes {
		return false
	}
	metadata := q.URL != nil || q.Name != nil || q.Description != nil
	switch q.Action {
	case "ADD_LINK":
		return q.TargetID == "" && q.URL != nil && q.Title == nil
	case "EDIT_LINK":
		return threadReadID(q.TargetID) && metadata && q.Title == nil
	case "DELETE_LINK", "DELETE_CARD":
		return threadReadID(q.TargetID) && !metadata && q.Title == nil
	case "CONVERT_CARD":
		return threadReadID(q.TargetID) && !metadata && q.Title != nil && strings.TrimSpace(*q.Title) != "" && len(*q.Title) <= MaxChangeBytes
	default:
		return false
	}
}

func (c *Client) ChangeMeeting(ctx context.Context, grant Credential, q MeetingChange) (string, error) {
	if !q.Valid() || q.Key == "" || q.ExpectedUserID == "" || q.ParentGrantID == "" {
		return "", failure("UNSAFE_REQUEST")
	}
	const operation = "mutation CLIMeetingChange($input:CLIMeetingChangeInput!){applyCLIMeetingChange(input:$input)}"
	expected := &q.TargetID
	if q.Action == "ADD_LINK" || q.Action == "CONVERT_CARD" {
		expected = nil
	}
	return c.submitPlanningOrWorkChange(ctx, grant, MeetingOrganizeScope, operation, "applyCLIMeetingChange", q, expected)
}
