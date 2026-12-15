package userauth

import (
	"context"
	"strings"
	"time"
)

type MeetingSchedule struct {
	WorkspaceID       string   `json:"workspaceId"`
	TeamID            string   `json:"teamId"`
	TemplateID        string   `json:"templateId"`
	Action            string   `json:"action"`
	StartDate         string   `json:"startDate"`
	Timezone          string   `json:"timezone"`
	RepeatType        string   `json:"repeatType"`
	DayOfWeek         []string `json:"dayOfWeek"`
	ExpectedUpdatedAt string   `json:"expectedUpdatedAt"`
	Key               string   `json:"idempotencyKey,omitempty"`
	ExpectedUserID    string   `json:"expectedUserId,omitempty"`
	ParentGrantID     string   `json:"parentGrantId,omitempty"`
}

func (q MeetingSchedule) Valid() bool {
	if !threadReadID(q.WorkspaceID) || !threadReadID(q.TeamID) || !threadReadID(q.TemplateID) || q.DayOfWeek == nil || q.Timezone == "" || q.Timezone == "Local" || len(q.Timezone) > 128 || len(q.Key) > 128 || strings.TrimSpace(q.Key) != q.Key {
		return false
	}
	if _, err := time.Parse(time.RFC3339Nano, q.ExpectedUpdatedAt); err != nil {
		return false
	}
	if date, err := time.Parse(time.DateOnly, q.StartDate); err != nil || date.Year() < 1 || date.Year() > 9998 {
		return false
	}
	if q.Action == "CREATE_ONCE" {
		return q.Timezone == "UTC" && q.RepeatType == "" && len(q.DayOfWeek) == 0
	}
	if q.Action != "SET_REPEAT" {
		return false
	}
	if _, err := time.LoadLocation(q.Timezone); err != nil {
		return false
	}
	if q.RepeatType == "daily" || q.RepeatType == "monthly" {
		return len(q.DayOfWeek) == 0
	}
	if q.RepeatType != "weekly" || len(q.DayOfWeek) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, d := range q.DayOfWeek {
		if len(d) != 1 || d[0] < '0' || d[0] > '6' || seen[d] {
			return false
		}
		seen[d] = true
	}
	return true
}

func (c *Client) ScheduleMeeting(ctx context.Context, grant Credential, q MeetingSchedule) (string, error) {
	if !q.Valid() || q.Key == "" || q.ExpectedUserID == "" || q.ParentGrantID == "" {
		return "", failure("UNSAFE_REQUEST")
	}
	const op = "mutation CLIScheduleMeeting($input:CLIMeetingScheduleInput!){scheduleCLIMeeting(input:$input)}"
	if q.Action == "SET_REPEAT" {
		return c.submitPlanningOrWorkChange(ctx, grant, MeetingScheduleScope, op, "scheduleCLIMeeting", q, &q.TemplateID)
	}
	id, err := c.submitPlanningOrWorkChange(ctx, grant, MeetingScheduleScope, op, "scheduleCLIMeeting", q, nil)
	if err == nil && id == q.TemplateID {
		return "", failure("WORK_CHANGE_UNCONFIRMED")
	}
	return id, err
}
