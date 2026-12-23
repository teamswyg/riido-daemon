// Package userapi reads Riido with a standalone authenticated user session.
package userapi

import (
	"context"
	"errors"
	"net/http"
)

const maxBodyBytes = 2 << 20

var (
	ErrInvalidResponse = errors.New("riido API returned an invalid response")
	ErrAuthentication  = errors.New("riido CLI authentication is required")
	ErrNotFound        = errors.New("the requested resource was not found")
	ErrPermission      = errors.New("the current user cannot read this resource")
	ErrRateLimited     = errors.New("riido API read rate limit was exceeded")
	ErrUnavailable     = errors.New("riido API is temporarily unavailable")
	ErrGraphQL         = errors.New("riido could not complete this read")
	ErrConflict        = errors.New("the requested resource version has changed")
	ErrInvalidRequest  = errors.New("the read request parameters are invalid")
	// ErrDataIntegrity means Riido cannot serve the stored data safely; the
	// same read will keep failing (server reason read_scope_integrity).
	ErrDataIntegrity = errors.New("the stored work data cannot be read safely")
)

type ReadClient interface {
	DoRead(context.Context, *http.Request) (*http.Response, error)
}
type Reader struct {
	Endpoint string
	Client   ReadClient
}
type Identity struct {
	Language              string `json:"language,omitempty"`
	ID                    string `json:"id"`
	Email                 string `json:"email,omitempty"`
	Username              string `json:"username,omitempty"`
	LoginType             string `json:"loginType,omitempty"`
	LastViewedWorkspaceID string `json:"lastViewedWorkspaceId,omitempty"`
}
type WorkParent struct {
	deletedNull, publishedNull, projectNull bool
	Title                                   *string      `json:"title,omitempty"`
	DeletedAt                               *string      `json:"deletedAt,omitempty"`
	ComponentType                           string       `json:"componentType,omitempty"`
	IsPublished                             *bool        `json:"isPublished,omitempty"`
	IsDone                                  *bool        `json:"isDone,omitempty"`
	Project                                 *WorkParent  `json:"project,omitempty"`
	Status                                  *WorkStatus  `json:"status,omitempty"`
	Members                                 []WorkMember `json:"componentMembers,omitempty"`
	Labels                                  []WorkLabel  `json:"componentLabels,omitempty"`
	ID                                      string       `json:"id"`
	KeyNumber                               *string      `json:"keyNumber"`
}
type Work struct {
	// Backlog is a task status. There is no separate backlog entity on a task.
	Backlog                   *struct{} `json:"backlog"`
	DueOffsetDays             *int      `json:"dueOffsetDays"`
	TemplateParticipantPreset *string   `json:"templateParticipantPreset"`
	TemplateParticipantIDs    *[]string `json:"templateParticipantIds,omitempty"`

	IsTemplate             *bool           `json:"isTemplate,omitempty"`
	IsPublished            *bool           `json:"isPublished,omitempty"`
	DoneDate               *string         `json:"doneDate"`
	CancelledAt            *string         `json:"cancelledAt"`
	CancellationReason     *string         `json:"cancellationReason"`
	ArchivedDate           *string         `json:"archivedDate"`
	DeletedAt              *string         `json:"deletedAt"`
	IsOnboardingComponent  *bool           `json:"isOnboardingComponent,omitempty"`
	NotificationSubscribed *bool           `json:"notificationSubscribed,omitempty"`
	CreatedBy              *WorkTeamMember `json:"createdBy,omitempty"`
	LastUpdatedBy          *WorkTeamMember `json:"lastUpdatedBy,omitempty"`
	Urgent                 *string         `json:"urgent"`
	Importance             *int            `json:"importance"`
	CanEdit                *bool           `json:"canEdit,omitempty"`
	Task                   *WorkParent     `json:"task"`
	Project                *WorkParent     `json:"project"`
	Milestone              *WorkParent     `json:"milestone"`
	WorkspaceID            string          `json:"workspaceId,omitempty"`
	ID                     string          `json:"id"`
	Title                  string          `json:"title"`
	ComponentType          string          `json:"componentType,omitempty"`
	KeyNumber              string          `json:"keyNumber,omitempty"`
	Description            *string         `json:"description,omitempty"`
	CreatedAt              string          `json:"createdAt,omitempty"`
	UpdatedAt              string          `json:"updatedAt,omitempty"`
	Document               *Document       `json:"document,omitempty"`
	StartDate              *string         `json:"startDate"`
	EndDate                *string         `json:"endDate"`
	Estimate               *int            `json:"estimate"`
	TotalPriorityScore     *int            `json:"totalPriorityScore"`
	IsDone                 bool            `json:"isDone"`
	IsArchived             bool            `json:"isArchived"`
	Status                 *WorkStatus     `json:"status"`
	ComponentMembers       []WorkMember    `json:"componentMembers"`
	ComponentLabels        []WorkLabel     `json:"componentLabels"`
}
type Document struct {
	nullHTML, omitted bool
	chars             *int
	ID                string `json:"id"`
	HTMLContent       string `json:"HTMLContent"`
	TiptapDocumentID  string `json:"tiptapDocumentId,omitempty"`
}
