package userauth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type changeCall func(context.Context, *Client, Credential) (string, error)

// A successful HTTP response does not prove the intended entity was changed.
func checkChangeReply(t *testing.T, scope, field string, send changeCall, reply, want, code string) {
	t.Helper()
	called := 0
	c := &Client{config: Config{Resource: "https://monolith.riido.io", Scopes: []string{scope}}, http: &http.Client{Transport: sessionRoundTrip(func(r *http.Request) (*http.Response, error) {
		called++
		defer r.Body.Close()
		payload, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(payload), field+"(") || r.Header.Get("Authorization") != "Bearer approved" {
			t.Fatal("unexpected operation or grant")
		}
		if reply == "lost" {
			return nil, io.ErrUnexpectedEOF
		}
		raw := fmt.Sprintf(`{"data":{%q:%q}}`, field, reply)
		if reply == "denied" {
			raw = `{"errors":[{"extensions":{"code":"permission_denied"}}]}`
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})}}
	id, err := send(t.Context(), c, Credential{AccessToken: "approved", TokenType: "Bearer", Scope: scope})
	if called != 1 || id != want {
		t.Fatalf("reply %q: returned id=%q error=%v requests=%d", reply, id, err, called)
	}
	var remote *Error
	if code == "" && err != nil || code != "" && (!errors.As(err, &remote) || remote.Code != code || strings.Contains(err.Error(), "other-item")) {
		t.Fatalf("reply %q: want code=%q, got %v", reply, code, err)
	}
}

func TestExistingChangeRejectsDifferentResultID(t *testing.T) {
	const target = "requested-item"
	tests := []struct {
		name, field, scope string
		send               changeCall
	}{
		{"work", "applyCLIWorkChange", WorkWriteScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.SubmitWorkChange(ctx, g, WorkChange{Action: "DONE", ComponentID: target})
		}},
		{"archive", "applyCLIWorkChange", WorkManageScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.SubmitWorkChange(ctx, g, WorkChange{Action: "ARCHIVE", ComponentID: target})
		}},
		{"intake", "applyCLIIntakeChange", PlanningManageScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.SubmitIntakeChange(ctx, g, IntakeChange{Action: "REJECT", IntakeID: target})
		}},
		{"backlog", "applyCLIBacklogChange", PlanningManageScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.SubmitBacklogChange(ctx, g, BacklogChange{Action: "UPDATE", BacklogID: target, SectionID: "section-to"})
		}},
		{"section", "applyCLIBacklogChange", PlanningManageScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.SubmitBacklogChange(ctx, g, BacklogChange{Action: "SECTION_DELETE", SectionID: target})
		}},
		{"sprint", "applyCLISprintChange", PlanningManageScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.SubmitSprintChange(ctx, g, SprintChange{Action: "ADD_WORK", SprintID: target, WorkID: "assigned-work"})
		}},
		{"trash", "trashCLIMeeting", MeetingTrashScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.TrashMeeting(ctx, g, MeetingTrash{MeetingID: target})
		}},
		{"meeting-link", "applyCLIMeetingChange", MeetingOrganizeScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.ChangeMeeting(ctx, g, MeetingChange{Action: "DELETE_LINK", WorkspaceID: "workspace", TeamID: "team", MeetingID: "meeting", TargetID: target, Key: "key", ExpectedUserID: "user", ParentGrantID: "parent"})
		}},
		{"meeting-body", "applyCLIMeetingEdit", MeetingEditScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			notes := "회의 결정"
			return c.ChangeDocument(ctx, g, DocumentChange{Kind: "meeting", WorkspaceID: "workspace", TeamID: "team", DocumentID: target, Description: &notes, ExpectedRevision: strings.Repeat("a", 64), Key: "key", ExpectedUserID: "user", ParentGrantID: "parent"})
		}},
		{"document", "applyCLIDocumentChange", DocumentManageScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.ChangeDocument(ctx, g, DocumentChange{Kind: "component", WorkspaceID: "workspace", TeamID: "team", DocumentID: target, VersionID: "version", ExpectedRevision: strings.Repeat("a", 64), Key: "key", ExpectedUserID: "user", ParentGrantID: "parent"})
		}},
		{"notification", "markCLIInboxRead", NotificationManageScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.MarkInboxRead(ctx, g, InboxChange{WorkspaceID: "workspace", NotificationID: target, ExpectedUserID: "user", ParentGrantID: "parent"})
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			checkChangeReply(t, tc.scope, tc.field, tc.send, target, target, "")
			for _, reply := range []string{"other-item", "", "lost"} {
				checkChangeReply(t, tc.scope, tc.field, tc.send, reply, "", "WORK_CHANGE_UNCONFIRMED")
			}
			checkChangeReply(t, tc.scope, tc.field, tc.send, "denied", "", "WORK_CHANGE_DENIED")
		})
	}
}

func TestNewChangeResultUsesAllocatedID(t *testing.T) {
	const returned = "new-id"
	for _, tc := range []struct {
		name, field, scope string
		send               changeCall
	}{
		{"work", "applyCLIWorkChange", WorkWriteScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.SubmitWorkChange(ctx, g, WorkChange{Action: "CREATE"})
		}},
		{"intake", "applyCLIIntakeChange", PlanningManageScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.SubmitIntakeChange(ctx, g, IntakeChange{Action: "CREATE"})
		}},
		{"approval", "applyCLIIntakeChange", PlanningManageScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.SubmitIntakeChange(ctx, g, IntakeChange{Action: "APPROVE", IntakeID: "original", Destination: "backlog"})
		}},
		{"backlog", "applyCLIBacklogChange", PlanningManageScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.SubmitBacklogChange(ctx, g, BacklogChange{Action: "CREATE", SectionID: "destination"})
		}},
		{"section", "applyCLIBacklogChange", PlanningManageScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.SubmitBacklogChange(ctx, g, BacklogChange{Action: "SECTION_CREATE"})
		}},
		{"sprint", "applyCLISprintChange", PlanningManageScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			return c.SubmitSprintChange(ctx, g, SprintChange{Action: "CREATE"})
		}},
		{"meeting-card", "applyCLIMeetingChange", MeetingOrganizeScope, func(ctx context.Context, c *Client, g Credential) (string, error) {
			title := "New task"
			return c.ChangeMeeting(ctx, g, MeetingChange{Action: "CONVERT_CARD", WorkspaceID: "workspace", TeamID: "team", MeetingID: "meeting", TargetID: "card", Title: &title, Key: "key", ExpectedUserID: "user", ParentGrantID: "parent"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkChangeReply(t, tc.scope, tc.field, tc.send, returned, returned, "")
			checkChangeReply(t, tc.scope, tc.field, tc.send, "bad id", "", "WORK_CHANGE_UNCONFIRMED")
		})
	}
}

func TestChangeScheduleAndSubscriptionResult(t *testing.T) {
	schedule := MeetingSchedule{Action: "SET_REPEAT", WorkspaceID: "workspace", TeamID: "team", TemplateID: "template", Key: "key", ExpectedUserID: "user", ParentGrantID: "parent", StartDate: "2026-12-11", Timezone: "UTC", RepeatType: "daily", DayOfWeek: []string{}, ExpectedUpdatedAt: "2026-12-10T11:00:00Z"}
	send := func(ctx context.Context, c *Client, g Credential) (string, error) {
		return c.ScheduleMeeting(ctx, g, schedule)
	}
	checkChangeReply(t, MeetingScheduleScope, "scheduleCLIMeeting", send, "template", "template", "")
	checkChangeReply(t, MeetingScheduleScope, "scheduleCLIMeeting", send, "other-item", "", "WORK_CHANGE_UNCONFIRMED")
	schedule.Action, schedule.RepeatType = "CREATE_ONCE", ""
	checkChangeReply(t, MeetingScheduleScope, "scheduleCLIMeeting", send, "template", "", "WORK_CHANGE_UNCONFIRMED")
	checkChangeReply(t, MeetingScheduleScope, "scheduleCLIMeeting", send, "meeting", "meeting", "")
	sub := func(ctx context.Context, c *Client, g Credential) (string, error) {
		return "", c.SetSubscription(ctx, g, SubscriptionChange{Kind: "work", WorkspaceID: "workspace", TeamID: "team", TargetID: "target", ExpectedUserID: "user", ParentGrantID: "parent"})
	}
	checkChangeReply(t, NotificationManageScope, "setCLINotificationSubscription", sub, "target", "", "")
	checkChangeReply(t, NotificationManageScope, "setCLINotificationSubscription", sub, "other-item", "", "WORK_CHANGE_UNCONFIRMED")
}
