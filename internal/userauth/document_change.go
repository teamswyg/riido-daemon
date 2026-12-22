package userauth

import (
	"context"
	"encoding/hex"
	"strings"
	"unicode/utf8"
)

type DocumentChange struct {
	InputFormat      *string `json:"inputFormat,omitempty"`
	WorkspaceID      string  `json:"workspaceId"`
	TeamID           string  `json:"teamId"`
	DocumentID       string  `json:"documentId"`
	Kind             string  `json:"kind"`
	Description      *string `json:"description,omitempty"`
	VersionID        string  `json:"versionId,omitempty"`
	ExpectedRevision string  `json:"expectedRevision"`
	Key              string  `json:"idempotencyKey,omitempty"`
	ExpectedUserID   string  `json:"expectedUserId,omitempty"`
	ParentGrantID    string  `json:"parentGrantId,omitempty"`
}

func (q DocumentChange) Valid() bool {
	if q.InputFormat != nil && (q.Description == nil || *q.InputFormat != "html" && *q.InputFormat != "markdown") {
		return false
	}

	if !threadReadID(q.WorkspaceID) || !threadReadID(q.TeamID) || !threadReadID(q.DocumentID) || len(q.ExpectedRevision) != 64 || strings.ToLower(q.ExpectedRevision) != q.ExpectedRevision || len(q.Key) > 128 || strings.TrimSpace(q.Key) != q.Key {
		return false
	}
	if _, err := hex.DecodeString(q.ExpectedRevision); err != nil {
		return false
	}
	if q.Description != nil {
		return (q.Kind == "backlog" || q.Kind == "intake" || q.Kind == "meeting") && q.VersionID == "" && len(*q.Description) <= 1<<20 && utf8.ValidString(*q.Description) && !strings.ContainsRune(*q.Description, 0)
	}
	return (q.Kind == "component" || q.Kind == "backlog" || q.Kind == "intake" || q.Kind == "meeting") && threadReadID(q.VersionID)
}

func (q DocumentChange) Scope() string {
	if q.Kind == "meeting" && q.Description != nil {
		return MeetingEditScope
	}
	return DocumentManageScope
}

func (c *Client) ChangeDocument(ctx context.Context, grant Credential, q DocumentChange) (string, error) {
	if !q.Valid() || q.Key == "" || q.ExpectedUserID == "" || q.ParentGrantID == "" {
		return "", failure("UNSAFE_REQUEST")
	}
	if q.Scope() == MeetingEditScope {
		const op = "mutation CLIEditMeetingBody($input:CLIDocumentChangeInput!){applyCLIMeetingEdit(body:$input)}"
		return c.submitPlanningOrWorkChange(ctx, grant, MeetingEditScope, op, "applyCLIMeetingEdit", q, &q.DocumentID)
	}
	const op = "mutation CLIChangeDocument($input:CLIDocumentChangeInput!){applyCLIDocumentChange(input:$input)}"
	return c.submitPlanningOrWorkChange(ctx, grant, DocumentManageScope, op, "applyCLIDocumentChange", q, &q.DocumentID)
}
