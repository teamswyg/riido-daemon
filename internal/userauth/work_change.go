package userauth

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
)

func ValidWorkRevision(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// Pointers preserve omitted fields, including the distinction between inheriting
// the web default assignee and explicitly creating an unassigned task.
type WorkFields struct {
	Attributes *map[string]any `json:"attributes,omitempty"`

	MetadataDescription      *string   `json:"metadataDescription,omitempty"`
	ClearMetadataDescription bool      `json:"clearMetadataDescription,omitempty"`
	CancellationReason       *string   `json:"cancellationReason,omitempty"`
	ProjectID                *string   `json:"projectId,omitempty"`
	MilestoneID              *string   `json:"milestoneId,omitempty"`
	ClearProject             bool      `json:"clearProject,omitempty"`
	ClearMilestone           bool      `json:"clearMilestone,omitempty"`
	AtOnce                   bool      `json:"atOnce,omitempty"`
	IsTemplate               bool      `json:"isTemplate,omitempty"`
	BoardOrder               *int      `json:"boardOrder,omitempty"`
	ComponentOrder           *int      `json:"componentOrder,omitempty"`
	InputFormat              *string   `json:"inputFormat,omitempty"`
	ClearParent              bool      `json:"clearParent,omitempty"`
	BacklogOnly              bool      `json:"backlogOnly,omitempty"`
	Urgent                   *string   `json:"urgent,omitempty"`
	Importance               *int      `json:"importance,omitempty"`
	ExpectedBodyRevision     string    `json:"expectedBodyRevision,omitempty"`
	StartDate                *string   `json:"startDate,omitempty"`
	EndDate                  *string   `json:"endDate,omitempty"`
	ClearStartDate           bool      `json:"clearStartDate,omitempty"`
	ClearEndDate             bool      `json:"clearEndDate,omitempty"`
	Estimate                 *int      `json:"estimate,omitempty"`
	ClearEstimate            bool      `json:"clearEstimate,omitempty"`
	PriorityIsRow            bool      `json:"priorityIsRow,omitempty"`
	PriorityID               *string   `json:"priorityId,omitempty"`
	PriorityScore            *float64  `json:"priorityScore,omitempty"`
	Title                    *string   `json:"title,omitempty"`
	TemplateID               *string   `json:"templateId,omitempty"`
	Description              *string   `json:"description,omitempty"`
	StatusID                 *string   `json:"statusId,omitempty"`
	AddMember                *string   `json:"addMember,omitempty"`
	RemoveMember             *string   `json:"removeMember,omitempty"`
	AddLabel                 *string   `json:"addLabel,omitempty"`
	RemoveLabel              *string   `json:"removeLabel,omitempty"`
	MemberIDs                *[]string `json:"memberIds,omitempty"`
	LabelIDs                 *[]string `json:"labelIds,omitempty"`
}

func (fields WorkFields) HasProjectChange() bool {
	return fields.ProjectID != nil || fields.MilestoneID != nil || fields.ClearProject || fields.ClearMilestone
}

func (fields WorkFields) HasAssignments() bool {
	return fields.MemberIDs != nil || fields.LabelIDs != nil || fields.AddMember != nil || fields.RemoveMember != nil || fields.AddLabel != nil || fields.RemoveLabel != nil
}

func (fields WorkFields) HasPlanning() bool {
	return fields.Estimate != nil || fields.ClearEstimate || fields.Urgent != nil || fields.Importance != nil
}

func (fields WorkFields) HasDates() bool {
	return fields.StartDate != nil || fields.EndDate != nil || fields.ClearStartDate || fields.ClearEndDate
}

type WorkChange struct {
	WorkFields
	ParentTaskID   *string `json:"parentTaskId,omitempty"`
	Action         string  `json:"action"`
	WorkspaceID    string  `json:"workspaceId"`
	TeamID         string  `json:"teamId"`
	ExpectedUserID string  `json:"expectedUserId"`
	ParentGrantID  string  `json:"parentGrantId"`
	ComponentID    string  `json:"componentId,omitempty"`

	ExpectedUpdatedAt string `json:"expectedUpdatedAt,omitempty"`
	Key               string `json:"idempotencyKey"`
}

func (change WorkChange) Scope() string {
	return change.Scopes()[0]
}

// The first grant authorizes applyCLIWorkChange. A move also requires the
// project grant that a standalone work move would use. CREATE keeps its
// original, dedicated hierarchy approval.
func (change WorkChange) Scopes() []string {
	move := change.HasProjectChange()
	parent := change.ParentTaskID != nil || change.ClearParent
	if change.AtOnce || change.Action == "CREATE" && (move || parent) {
		return []string{WorkHierarchyScope}
	}
	switch change.Action {
	case "ARCHIVE", "RESTORE", "TRASH":
		return []string{WorkManageScope}
	case "UPDATE":
		var scopes []string
		if parent {
			scopes = append(scopes, WorkHierarchyScope)
		}
		var deadline, participants bool
		if change.Attributes != nil {
			_, deadline = (*change.Attributes)["dueOffsetDays"]
			_, participants = (*change.Attributes)["templateParticipantIds"]
		}
		if participants || change.Description != nil || change.MetadataDescription != nil || change.ClearMetadataDescription || change.CancellationReason != nil || change.HasAssignments() || change.PriorityID != nil {
			scopes = append(scopes, WorkManageScope)
		} else if change.Title != nil || change.StatusID != nil || change.ComponentOrder != nil || change.BoardOrder != nil || !parent && !deadline && !change.HasDates() && !change.HasPlanning() {
			scopes = append(scopes, WorkWriteScope)
		}
		if deadline || change.HasDates() {
			scopes = append(scopes, WorkDatesScope)
		}
		if change.HasPlanning() {
			scopes = append(scopes, PlanningManageScope)
		}
		if move {
			scopes = append(scopes, ProjectManageScope)
		}
		return scopes
	default:
		return []string{WorkWriteScope}
	}
}

func (c *Client) SubmitWorkChange(ctx context.Context, grant Credential, input WorkChange, additional ...Credential) (string, error) {
	if input.PriorityIsRow {
		return "", failure("UNSAFE_REQUEST")
	}
	scopes := input.Scopes()
	if len(additional) != len(scopes)-1 {
		return "", failure("UNSAFE_REQUEST")
	}
	for i, g := range additional {
		if g.Scope != scopes[i+1] || g.TokenType != "Bearer" || g.RefreshToken != "" || g.AccessToken == "" || strings.ContainsAny(g.AccessToken, ", \r\n\t") {
			return "", failure("UNSAFE_REQUEST")
		}
	}
	const op = "mutation CLIWorkChange($input:CLIWorkChangeInput!){applyCLIWorkChange(input:$input)}"
	expected := &input.ComponentID
	if input.Action == "CREATE" {
		expected = nil
	}
	return c.submitPlanningOrWorkChange(ctx, grant, scopes[0], op, "applyCLIWorkChange", input, expected, additional...)
}

// A nil expectedID is reserved for operations that return a newly assigned ID.
// A mismatched response cannot confirm a write, even if it contains a valid ID.
func (c *Client) submitPlanningOrWorkChange(ctx context.Context, grant Credential, scope, operation, field string, input any, expectedID *string, additional ...Credential) (string, error) {
	if !c.validChangeGrant(grant, scope) {
		return "", failure("UNSAFE_REQUEST")
	}
	payload := map[string]any{"query": operation, "variables": map[string]any{"input": input}}
	receipt, limit := requestDocumentReceipt(ctx, input, payload)
	component := requestComponentReceipt(ctx, input, payload)
	planning := requestPlanningReceipt(ctx, input, payload)
	comment := requestAgentCommentReceipt(ctx, field, payload)
	if planning != nil {
		limit = max(limit, 64<<10)
		if q, ok := input.(BacklogChange); ok && q.Action == "LABELS" {
			limit = max(limit, 1024+6*int64(len(q.AddLabelIDs)+len(q.RemoveLabelIDs)))
		}
	}
	if component != nil {
		// Include space for the per-ID result of each validated relation change.
		limit = max(limit, 512<<10)
		if q, ok := input.(ProjectChange); ok {
			for _, key := range []string{"addMemberIds", "removeMemberIds", "addLabelIds", "removeLabelIds"} {
				ids, _ := q.Attributes[key].([]any)
				limit = min(int64(MaxChangeBytes), limit+int64(len(ids))*1024)
			}
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	raw, status, err := c.postSessionWriteLimited(ctx, c.config.Resource+"/graphql", grant.AccessToken, body, limit, additional...)
	id, err := changeResult(raw, status, err, field, expectedID)
	if err == nil && receipt != nil {
		receipt.capture(raw, input, id)
	}
	if err == nil && comment != nil {
		comment.captureAgentComment(raw, id)
	}
	if err == nil && planning != nil {
		planning.capture(raw, id)
	}
	if err == nil && component != nil {
		component.capture(raw, id)
	}
	return id, err
}

func (c *Client) validChangeGrant(grant Credential, scope string) bool {
	return len(c.config.Scopes) == 1 && c.config.Scopes[0] == scope && grant.Scope == scope && grant.TokenType == "Bearer" && grant.AccessToken != "" && grant.RefreshToken == ""
}

func changeResult(raw []byte, status int, err error, field string, expectedID *string) (string, error) {
	if err != nil {
		return "", failure("WORK_CHANGE_UNCONFIRMED")
	}
	if status == http.StatusUnauthorized {
		return "", ErrReauthRequired
	}
	if status == http.StatusConflict && (field == "applyCLIWorkChange" || field == "applyCLIMeetingEdit" || field == "requestCLIAgentWork") {
		return "", failure("WORK_CHANGE_CONFLICT")
	}
	if status == http.StatusTooManyRequests {
		return "", failure("WORK_CHANGE_RATE_LIMITED")
	}
	if field == "applyCLIWorkChange" && status == http.StatusNotFound {
		return "", failure("WORK_CHANGE_NOT_FOUND")
	}
	if status == http.StatusForbidden {
		return "", failure("WORK_CHANGE_DENIED")
	}
	var out struct {
		Data   map[string]string `json:"data"`
		Errors []struct {
			Extensions struct {
				Code   string `json:"code"`
				Reason string `json:"reason"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	if status != http.StatusOK || json.Unmarshal(raw, &out) != nil {
		return "", failure("WORK_CHANGE_UNCONFIRMED")
	}
	if len(out.Errors) > 0 {
		for _, issue := range out.Errors {
			if issue.Extensions.Code == "authentication_required" {
				return "", ErrReauthRequired
			}
		}
		ext := out.Errors[0].Extensions
		if ext.Code == "permission_denied" && ext.Reason == "plan_limit_exceeded" {
			return "", failure("WORK_CHANGE_LIMIT")
		}
		if field == "applyCLIWorkChange" && ext.Code == "not_found" {
			return "", failure("WORK_CHANGE_NOT_FOUND")
		}
		// The server rolled the whole request back. Any other unavailable reply
		// leaves the outcome unknown.
		if len(out.Errors) == 1 && ext.Code == "service_unavailable" && ext.Reason == "document_provider_replacing" {
			return "", ErrDocumentServerReplacing
		}
		switch ext.Code {
		case "rate_limited":
			return "", failure("WORK_CHANGE_RATE_LIMITED")
		case "resource_exhausted", "plan_limit_exceeded":
			return "", failure("WORK_CHANGE_LIMIT")
		case "permission_denied", "not_found":
			return "", failure("WORK_CHANGE_DENIED")
		case "conflict":
			return "", failure("WORK_CHANGE_CONFLICT")
		case "invalid_argument", "invalid_request", "already_exists":
			return "", failure("WORK_CHANGE_INVALID")
		default:
			return "", failure("WORK_CHANGE_UNCONFIRMED")
		}
	}
	id := out.Data[field]
	if !threadReadID(id) || expectedID != nil && id != *expectedID {
		return "", failure("WORK_CHANGE_UNCONFIRMED")
	}
	return id, nil
}
