package userauth

import (
	"context"
	"encoding/hex"
	"strings"
	"time"
	"unicode/utf8"
)

type ProjectMove struct {
	TeamID        string  `json:"teamId"`
	Destination   string  `json:"destination"`
	DestinationID *string `json:"destinationId,omitempty"`
}

func (m ProjectMove) Valid() bool {
	if !threadReadID(m.TeamID) || len(m.TeamID) > 128 {
		return false
	}
	switch m.Destination {
	case "project", "milestone":
		return m.DestinationID != nil && threadReadID(*m.DestinationID) && len(*m.DestinationID) <= 128
	case "no_project", "no_milestone":
		return m.DestinationID == nil
	}
	return false
}

type ProjectChange struct {
	MetadataDescription      *string        `json:"metadataDescription,omitempty"`
	ClearMetadataDescription bool           `json:"clearMetadataDescription,omitempty"`
	InputFormat              *string        `json:"inputFormat,omitempty"`
	AddMember                *string        `json:"addMember,omitempty"`
	RemoveMember             *string        `json:"removeMember,omitempty"`
	AddLabel                 *string        `json:"addLabel,omitempty"`
	RemoveLabel              *string        `json:"removeLabel,omitempty"`
	Attributes               map[string]any `json:"attributes,omitempty"`

	Description          *string      `json:"description,omitempty"`
	ExpectedBodyRevision string       `json:"expectedBodyRevision,omitempty"`
	Move                 *ProjectMove `json:"move,omitempty"`
	WorkspaceID          string       `json:"workspaceId"`
	ExpectedUserID       string       `json:"expectedUserId,omitempty"`
	ParentGrantID        string       `json:"parentGrantId,omitempty"`
	Key                  string       `json:"idempotencyKey,omitempty"`
	Action               string       `json:"action"`
	Kind                 string       `json:"kind"`
	Title                *string      `json:"title,omitempty"`
	ProjectID            *string      `json:"projectId,omitempty"`
	ComponentID          *string      `json:"componentId,omitempty"`
	ExpectedUpdatedAt    string       `json:"expectedUpdatedAt,omitempty"`
	StartDate            *string      `json:"startDate,omitempty"`
	EndDate              *string      `json:"endDate,omitempty"`
	ClearStartDate       bool         `json:"clearStartDate,omitempty"`
	ClearEndDate         bool         `json:"clearEndDate,omitempty"`
}

func (q ProjectChange) Valid() bool {
	if !q.validRelationDeltas() {
		return false
	}
	metadata := q.MetadataDescription != nil || q.ClearMetadataDescription
	if metadata && (q.Action != "UPDATE" || !ValidMetadataDescription(q.MetadataDescription, q.ClearMetadataDescription)) {
		return false
	}
	if q.InputFormat != nil && (q.Description == nil || *q.InputFormat != "html" && *q.InputFormat != "markdown") {
		return false
	}

	delta := q.AddMember != nil || q.RemoveMember != nil || q.AddLabel != nil || q.RemoveLabel != nil
	if delta {
		if q.Action != "UPDATE" {
			return false
		}
		for _, pair := range []struct {
			key         string
			add, remove *string
		}{{"memberIds", q.AddMember, q.RemoveMember}, {"labelIds", q.AddLabel, q.RemoveLabel}} {
			if pair.add == nil && pair.remove == nil {
				continue
			}
			if _, ok := q.Attributes[pair.key]; ok || pair.add != nil && pair.remove != nil && *pair.add == *pair.remove {
				return false
			}
			for _, id := range []*string{pair.add, pair.remove} {
				if id != nil && (!threadReadID(*id) || len(*id) > 128) {
					return false
				}
			}
		}
	}
	if q.ProjectID != nil && q.Action != "CREATE" {
		id := q.ProjectID
		if q.Kind != "milestone" || q.Action != "UPDATE" || (!threadReadID(*id) || len(*id) > 128) {
			return false
		}
	}

	if !ValidCLIAttributes(q.Kind+"."+strings.ToLower(q.Action), q.Attributes) {
		return false
	}
	if !threadReadID(q.WorkspaceID) || len(q.WorkspaceID) > 128 || len(q.Key) > 128 || strings.TrimSpace(q.Key) != q.Key {
		return false
	}
	if q.Title != nil && (strings.TrimSpace(*q.Title) == "" || !utf8.ValidString(*q.Title) || strings.ContainsRune(*q.Title, 0) || len(*q.Title) > 4096) {
		return false
	}
	if q.Description != nil {
		if q.Action != "UPDATE" || len(*q.Description) > 1<<20 || !utf8.ValidString(*q.Description) || strings.ContainsRune(*q.Description, 0) || len(q.ExpectedBodyRevision) != 64 || strings.ToLower(q.ExpectedBodyRevision) != q.ExpectedBodyRevision {
			return false
		}
		if _, err := hex.DecodeString(q.ExpectedBodyRevision); err != nil {
			return false
		}
	} else if q.ExpectedBodyRevision != "" {
		return false
	}
	hasDates := q.StartDate != nil || q.EndDate != nil || q.ClearStartDate || q.ClearEndDate
	if q.Action == "MOVE" {
		_, err := time.Parse(time.RFC3339Nano, q.ExpectedUpdatedAt)
		return err == nil && q.Kind == "task" && q.Move != nil && q.Move.Valid() && q.ComponentID != nil && threadReadID(*q.ComponentID) && len(*q.ComponentID) <= 128 && q.Title == nil && q.ProjectID == nil && !hasDates
	}
	if q.Move != nil || (q.Kind != "project" && q.Kind != "milestone") {
		return false
	}
	switch q.Action {
	case "CREATE":
		return q.Title != nil && q.ComponentID == nil && q.ExpectedUpdatedAt == "" && !hasDates && (q.Kind == "project" && q.ProjectID == nil || q.Kind == "milestone" && q.ProjectID != nil && threadReadID(*q.ProjectID) && len(*q.ProjectID) <= 128)
	case "UPDATE", "ARCHIVE", "RESTORE", "TRASH":
		if q.ComponentID == nil || !threadReadID(*q.ComponentID) || len(*q.ComponentID) > 128 {
			return false
		}
		if _, err := time.Parse(time.RFC3339Nano, q.ExpectedUpdatedAt); err != nil {
			return false
		}
		if q.Action != "UPDATE" {
			return q.Title == nil && !hasDates
		}
		if (!metadata && q.Title == nil && q.Description == nil && q.Attributes == nil && !delta && q.ProjectID == nil && !hasDates) || q.Kind == "milestone" && (q.StartDate != nil || q.ClearStartDate) || q.StartDate != nil && q.ClearStartDate || q.EndDate != nil && q.ClearEndDate {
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

func (q ProjectChange) validRelationDeltas() bool {
	for _, group := range []struct {
		kind, replacement string
		add, remove       *string
	}{
		{"MemberIds", "memberIds", q.AddMember, q.RemoveMember},
		{"LabelIds", "labelIds", q.AddLabel, q.RemoveLabel},
	} {
		seen := map[string]bool{}
		for _, action := range []string{"add", "remove"} {
			v, ok := q.Attributes[action+group.kind]
			if !ok {
				continue
			}
			if _, replace := q.Attributes[group.replacement]; replace || group.add != nil || group.remove != nil || q.Action != "UPDATE" {
				return false
			}
			items, ok := v.([]any)
			if !ok || len(items) == 0 || len(items) > 256 {
				return false
			}
			for _, item := range items {
				id, ok := item.(string)
				if !ok || !threadReadID(id) || len(id) > 128 || seen[id] {
					return false
				}
				seen[id] = true
			}
		}
	}
	return true
}
