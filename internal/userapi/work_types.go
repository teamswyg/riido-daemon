package userapi

import "encoding/json"

type WorkStatus struct {
	StatusOrder  *int            `json:"statusOrder,omitempty"`
	StatusColor  *string         `json:"statusColor,omitempty"`
	ColorPalette json.RawMessage `json:"colorPalette,omitempty"`
	ID           string          `json:"id"`
	StatusName   string          `json:"statusName"`
	StatusType   string          `json:"statusType"`
}

type WorkMember struct {
	ID              string                 `json:"id"`
	MemberOrder     int                    `json:"memberOrder"`
	TeamMember      *WorkTeamMember        `json:"teamMember"`
	WorkspaceMember *NativeWorkspaceMember `json:"workspaceMember,omitempty"`
}

// Native workspace members are kept distinct from historical team members.
type NativeWorkspaceMember struct {
	ID       string `json:"id"`
	Nickname string `json:"nickname"`
	Status   string `json:"status"`
}

type WorkTeamMember struct {
	ID               string                `json:"id"`
	Status           string                `json:"status"`
	WorkspaceProfile *WorkWorkspaceProfile `json:"workspaceProfile"`
}

type WorkWorkspaceProfile struct {
	Avatar   json.RawMessage `json:"avatar,omitempty"`
	Nickname string          `json:"nickname"`
	Status   string          `json:"status"`
}

type WorkLabel struct {
	ID         string         `json:"id"`
	LabelOrder int            `json:"labelOrder"`
	Label      *WorkLabelInfo `json:"label"`
}

type WorkLabelInfo struct {
	LabelOrder   *int            `json:"labelOrder,omitempty"`
	LabelColor   *string         `json:"labelColor,omitempty"`
	ColorPalette json.RawMessage `json:"colorPalette,omitempty"`
	ID           string          `json:"id"`
	LabelName    string          `json:"labelName"`
}
