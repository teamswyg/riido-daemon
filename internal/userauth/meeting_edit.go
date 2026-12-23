package userauth

import (
	"context"
	"encoding/hex"
	"strings"
	"time"
	"unicode/utf8"
)

type MeetingEdit struct {
	MemberID         *string `json:"memberId,omitempty"`
	InputFormat      *string `json:"inputFormat,omitempty"`
	Description      *string `json:"description,omitempty"`
	Location         *string `json:"location,omitempty"`
	Online           *bool   `json:"online,omitempty"`
	AllDay           *bool   `json:"allDay,omitempty"`
	Color            *string `json:"color,omitempty"`
	PaletteID        *string `json:"paletteId,omitempty"`
	ClearDescription *bool   `json:"clearDescription,omitempty"`
	ClearLocation    *bool   `json:"clearLocation,omitempty"`
	ClearColor       *bool   `json:"clearColor,omitempty"`

	WorkspaceID       string  `json:"workspaceId"`
	TeamID            string  `json:"teamId"`
	ExpectedUserID    string  `json:"expectedUserId,omitempty"`
	ParentGrantID     string  `json:"parentGrantId,omitempty"`
	Key               string  `json:"idempotencyKey,omitempty"`
	Action            string  `json:"action"`
	MeetingID         string  `json:"meetingId,omitempty"`
	TargetID          string  `json:"targetId,omitempty"`
	Title             string  `json:"title,omitempty"`
	StartTime         string  `json:"startTime,omitempty"`
	EndTime           string  `json:"endTime,omitempty"`
	ExpectedUpdatedAt string  `json:"expectedUpdatedAt,omitempty"`
	Body              *string `json:"body,omitempty"`
	ExpectedRevision  *string `json:"expectedRevision,omitempty"`
}

func (q MeetingEdit) Valid() bool {
	if q.MemberID != nil && (q.Action != "ADD_CARD" || strings.TrimSpace(*q.MemberID) == "" || len(*q.MemberID) > 128) {
		return false
	}
	if q.InputFormat != nil && ((q.Action != "ADD_CARD" && q.Action != "EDIT_CARD") || (*q.InputFormat != "html" && *q.InputFormat != "text" && *q.InputFormat != "markdown")) {
		return false
	}
	if !threadReadID(q.WorkspaceID) || !threadReadID(q.TeamID) || len(q.Key) > 128 || strings.TrimSpace(q.Key) != q.Key || len(q.Title) > MaxChangeBytes || !utf8.ValidString(q.Title) || strings.ContainsRune(q.Title, 0) {
		return false
	}
	if q.TargetID != "" && (!threadReadID(q.TargetID) || len(q.TargetID) > 128) {
		return false
	}
	for _, v := range []*string{q.Body, q.ExpectedRevision} {
		if v != nil && (len(*v) > MaxChangeBytes || !utf8.ValidString(*v) || strings.ContainsRune(*v, 0)) {
			return false
		}
	}
	if !q.metadataValid() {
		return false
	}
	if q.Action == "CREATE" {
		// Omitting the whole schedule uses the native meeting defaults. A
		// partially specified schedule must never turn into a different time.
		defaults := q.Title == "" && q.StartTime == "" && q.EndTime == "" && q.Description == nil && q.Location == nil && q.Online == nil && q.AllDay == nil
		scheduled := strings.TrimSpace(q.Title) != "" && q.StartTime != "" && q.EndTime != ""
		return q.MeetingID == "" && q.TargetID == "" && q.Body == nil && q.ExpectedRevision == nil && q.ExpectedUpdatedAt == "" && (defaults || scheduled)
	}
	if !threadReadID(q.MeetingID) || len(q.MeetingID) > 128 {
		return false
	}
	if q.Action == "RENAME" {
		_, err := time.Parse(time.RFC3339Nano, q.ExpectedUpdatedAt)
		return err == nil && q.TargetID == "" && (strings.TrimSpace(q.Title) != "" || q.hasMetadata() || q.StartTime != "" || q.EndTime != "") && q.Body == nil && q.ExpectedRevision == nil
	}
	if q.Title != "" || q.ExpectedUpdatedAt != "" {
		return false
	}
	switch q.Action {
	case "ADD_CARD":
		return q.Body != nil && strings.TrimSpace(*q.Body) != "" && q.ExpectedRevision == nil
	case "EDIT_CARD":
		if q.TargetID == "" || q.Body == nil || q.ExpectedRevision == nil || len(*q.ExpectedRevision) != 64 || strings.ToLower(*q.ExpectedRevision) != *q.ExpectedRevision {
			return false
		}
		_, err := hex.DecodeString(*q.ExpectedRevision)
		return err == nil
	case "LINK_WORK", "UNLINK_WORK":
		return q.TargetID != "" && q.Body == nil && q.ExpectedRevision == nil
	default:
		return false
	}
}

func (c *Client) EditMeeting(ctx context.Context, grant Credential, q MeetingEdit) (string, error) {
	if !q.Valid() || q.Key == "" || q.ExpectedUserID == "" || q.ParentGrantID == "" {
		return "", failure("UNSAFE_REQUEST")
	}
	var expected *string
	switch q.Action {
	case "RENAME":
		expected = &q.MeetingID
	case "EDIT_CARD", "LINK_WORK", "UNLINK_WORK":
		expected = &q.TargetID
	}
	const op = "mutation CLIEditMeeting($input:CLIMeetingEditInput!){applyCLIMeetingEdit(change:$input)}"
	return c.submitPlanningOrWorkChange(ctx, grant, MeetingEditScope, op, "applyCLIMeetingEdit", q, expected)
}

func (q MeetingEdit) hasMetadata() bool {
	return q.Description != nil || q.Location != nil || q.Online != nil || q.AllDay != nil || q.Color != nil || q.PaletteID != nil || q.ClearDescription != nil || q.ClearLocation != nil || q.ClearColor != nil
}

func (q MeetingEdit) metadataValid() bool {
	if q.Action != "CREATE" && q.Action != "RENAME" {
		return !q.hasMetadata() && q.StartTime == "" && q.EndTime == ""
	}
	if q.Title != "" && strings.TrimSpace(q.Title) == "" {
		return false
	}
	for _, s := range []*string{q.Description, q.Location, q.Color, q.PaletteID} {
		if s != nil && (len(*s) > MaxChangeBytes || strings.ContainsRune(*s, 0)) {
			return false
		}
	}
	if q.Color != nil && (q.PaletteID != nil || len(*q.Color) > 128 || *q.Color == "") || q.PaletteID != nil && (len(*q.PaletteID) > 128 || *q.PaletteID == "") {
		return false
	}
	for _, c := range []struct {
		clear *bool
		set   bool
	}{{q.ClearDescription, q.Description != nil}, {q.ClearLocation, q.Location != nil}, {q.ClearColor, q.Color != nil || q.PaletteID != nil}} {
		if c.clear != nil && (!*c.clear || c.set || q.Action != "RENAME") {
			return false
		}
	}
	start, e1 := time.Parse(time.RFC3339Nano, q.StartTime)
	end, e2 := time.Parse(time.RFC3339Nano, q.EndTime)
	return (q.StartTime == "" || e1 == nil) && (q.EndTime == "" || e2 == nil) && (q.StartTime == "" || q.EndTime == "" || end.After(start))
}
