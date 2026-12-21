package userauth

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

const (
	CommentWriteScope       = "comment:write"
	AgentExecuteScope       = "agent:execute"
	SessionWriteScope       = "session:write"
	WorkWriteScope          = "work:write"
	WorkManageScope         = "work:manage"
	WorkMaterialsScope      = "work:materials"
	WorkRelationsScope      = "work:relations"
	WorkHierarchyScope      = "work:hierarchy"
	WorkDatesScope          = "work:dates"
	PlanningManageScope     = "planning:manage"
	MeetingTrashScope       = "meeting:trash"
	ProjectManageScope      = "project:manage"
	MeetingEditScope        = "meeting:edit"
	MeetingOrganizeScope    = "meeting:organize"
	MeetingScheduleScope    = "meeting:schedule"
	NotificationManageScope = "notification:manage"
	DocumentManageScope     = "document:manage"
	ReactionWriteScope      = "reaction:write"
	CommentManageScope      = "comment:manage"
)

func IsWriteScope(value string) bool {
	return value == CommentWriteScope || value == SessionWriteScope || value == AgentExecuteScope || value == WorkWriteScope || value == WorkManageScope || value == WorkMaterialsScope || value == WorkRelationsScope || value == WorkHierarchyScope || value == WorkDatesScope || value == ReactionWriteScope || value == MeetingOrganizeScope || value == ProjectManageScope || value == MeetingEditScope || value == MeetingScheduleScope || value == NotificationManageScope || value == DocumentManageScope || value == MeetingTrashScope || value == PlanningManageScope || value == CommentManageScope
}

type CommentReceipt struct {
	ID              string  `json:"id"`
	Status          int     `json:"status"`
	ParentCommentID *string `json:"parentCommentId"`
}

type CommentWrite struct {
	InputFormat      string          `json:"inputFormat,omitempty"`
	Receipt          *CommentReceipt `json:"-"`
	WorkspaceLocator bool            `json:"-"`
	Emoji            string          `json:"emoji,omitempty"`
	ComponentID      string          `json:"componentId"`
	TeamID           string          `json:"teamId"`
	ExpectedUserID   string          `json:"expectedUserId"`
	Body             string          `json:"body,omitempty"`
	Key              string          `json:"idempotencyKey"`
	ParentID         string          `json:"parentId,omitempty"`
	Action           string          `json:"action,omitempty"`
	WorkspaceID      string          `json:"workspaceId,omitempty"`
	ParentGrantID    string          `json:"parentGrantId,omitempty"`
	CommentID        string          `json:"commentId,omitempty"`
}

func (q CommentWrite) Scope() string {
	switch q.Action {
	case "", "ADD", "REPLY":
		return CommentWriteScope
	case "REACT":
		return ReactionWriteScope
	case "UPDATE", "DELETE":
		return CommentManageScope
	default:
		return ""
	}
}

// A scope-specific client accepts only its fixed GraphQL operation. The
// authorization is never added to the read-session store.
func (c *Client) SubmitComment(ctx context.Context, grant Credential, input CommentWrite) (string, error) {
	if len(c.config.Scopes) != 1 || input.Scope() == "" || c.config.Scopes[0] != input.Scope() || grant.Scope != input.Scope() || grant.TokenType != "Bearer" || grant.AccessToken == "" || grant.RefreshToken != "" {
		return "", failure("INVALID_RESPONSE")
	}
	mutation := `mutation CLIAddCommentOnce($componentId:String!,$teamId:String!,$body:String!,$parentId:String,$expectedUserId:String!,$idempotencyKey:String!) {
        addComponentCommentOnce(componentId:$componentId,teamId:$teamId,body:$body,parentId:$parentId,expectedUserId:$expectedUserId,idempotencyKey:$idempotencyKey)
    }`
	if input.InputFormat != "" && (input.Scope() != CommentWriteScope || input.InputFormat != "text" && input.InputFormat != "html") {
		return "", failure("COMMENT_INVALID")
	}
	if input.InputFormat == "html" {
		// Use an explicit optional argument so an older server cannot silently
		// create a plain-text comment containing literal HTML.
		mutation = `mutation CLIAddFormattedCommentOnce($componentId:String!,$teamId:String!,$body:String!,$parentId:String,$expectedUserId:String!,$idempotencyKey:String!,$inputFormat:String) {
   addComponentCommentOnce(componentId:$componentId,teamId:$teamId,body:$body,parentId:$parentId,expectedUserId:$expectedUserId,idempotencyKey:$idempotencyKey,inputFormat:$inputFormat)
  }`
	} else {
		input.InputFormat = ""
	}
	field := "addComponentCommentOnce"
	var variables any
	if input.Scope() == CommentManageScope || input.Scope() == ReactionWriteScope {
		field = "applyCLICommentChange"
		mutation = "mutation CLIChangeComment($input:CLICommentChangeInput!){applyCLICommentChange(input:$input)}"
		variables = map[string]CommentWrite{"input": input}
	} else {
		input.Action = ""
		input.ParentGrantID = ""
		input.WorkspaceID = ""
		input.CommentID = ""
		variables = input
	}
	request := map[string]any{"query": mutation, "variables": variables}
	if input.Receipt != nil && input.Scope() == CommentWriteScope {
		*input.Receipt = CommentReceipt{}
		request["extensions"] = map[string]string{"riidoComment": "full"}
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.config.Resource+"/graphql", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+grant.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return "", failure("COMMENT_NOT_CONFIRMED")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 16<<10+1))
	if err != nil || len(raw) > 16<<10 {
		return "", failure("COMMENT_NOT_CONFIRMED")
	}
	if res.StatusCode != http.StatusOK {
		return "", oauthError(res.StatusCode, raw)
	}
	var out struct {
		Data   map[string]string `json:"data"`
		Errors []struct {
			Extensions struct {
				Code string `json:"code"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return "", failure("COMMENT_NOT_CONFIRMED")
	}
	if len(out.Errors) > 0 {
		switch out.Errors[0].Extensions.Code {
		case "authentication_required", "permission_denied", "not_found":
			return "", failure("COMMENT_DENIED")
		case "invalid_argument", "invalid_request", "conflict", "already_exists":
			return "", failure("COMMENT_INVALID")
		}
		return "", failure("COMMENT_NOT_CONFIRMED")
	}
	id := out.Data[field]
	if (input.Scope() == CommentManageScope || input.Scope() == ReactionWriteScope) && id != input.CommentID {
		return "", failure("COMMENT_NOT_CONFIRMED")
	}
	if len(id) < 8 || len(id) > 64 || strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
		return "", failure("COMMENT_NOT_CONFIRMED")
	}
	if input.Receipt != nil && input.Scope() == CommentWriteScope {
		// Keep the confirmed scalar even when an older server omits the opt-in
		// result. Never associate a receipt for another ID or parent.
		var response struct {
			Extensions struct{ RiidoComment CommentReceipt }
		}
		if json.Unmarshal(raw, &response) == nil {
			r := response.Extensions.RiidoComment
			matchesParent := r.ParentCommentID == nil && input.ParentID == "" || r.ParentCommentID != nil && *r.ParentCommentID == input.ParentID
			if r.ID == id && r.Status == http.StatusCreated && matchesParent {
				*input.Receipt = r
			}
		}
	}
	return id, nil
}
