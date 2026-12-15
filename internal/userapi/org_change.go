package userapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type OrganizationInput struct {
	Action      string `json:"action"`
	WorkspaceID string `json:"workspaceId"`
	Name        string `json:"name,omitempty"`
	TeamID      string `json:"teamId,omitempty"`
	TeamKey     string `json:"teamKey,omitempty"`
	Email       string `json:"email,omitempty"`
	Role        string `json:"role,omitempty"`
	MemberID    string `json:"memberId,omitempty"`
}

type OrganizationChange struct {
	RequestID          string `json:"requestId"`
	State              string `json:"state"`
	Action             string `json:"action"`
	WorkspaceID        string `json:"workspaceId"`
	CreatedWorkspaceID string `json:"createdWorkspaceId,omitempty"`
	ApprovalURL        string `json:"approvalUrl,omitempty"`
}

var (
	orgRequestID = regexp.MustCompile(`^[a-f0-9]{64}$`)
	orgKey       = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,14}$`)
)

func ValidOrgRequestID(id string) bool { return orgRequestID.MatchString(id) }

func (i OrganizationInput) Valid() bool {
	if !ValidThreadReadID(i.WorkspaceID) || len(i.WorkspaceID) > 128 {
		return false
	}
	if i.TeamID != "" && (!ValidThreadReadID(i.TeamID) || len(i.TeamID) > 128) || i.MemberID != "" && (!ValidThreadReadID(i.MemberID) || len(i.MemberID) > 128) {
		return false
	}
	if i.Name != "" && (!utf8.ValidString(i.Name) || strings.TrimSpace(i.Name) != i.Name || utf8.RuneCountInString(i.Name) > 40 || strings.IndexFunc(i.Name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0) {
		return false
	}
	if i.Role != "" && i.Role != "admin" && i.Role != "manager" && i.Role != "member" {
		return false
	}
	if i.Email != "" {
		a, err := mail.ParseAddress(i.Email)
		if err != nil || a.Address != i.Email || len(i.Email) > 254 {
			return false
		}
	}
	if i.TeamKey != "" && !orgKey.MatchString(i.TeamKey) {
		return false
	}
	var name, team, key, email, member, role bool
	switch i.Action {
	case "workspace-create", "workspace-rename":
		name = true
	case "workspace-delete":
	case "team-create":
		name, key = true, true
	case "team-rename":
		name, team = true, true
	case "team-delete":
		team = true
	case "member-invite":
		email, role = true, true
	case "member-role":
		member, role = true, true
	default:
		return false
	}
	return name == (i.Name != "") && team == (i.TeamID != "") && key == (i.TeamKey != "") && email == (i.Email != "") && member == (i.MemberID != "") && role == (i.Role != "")
}

const organizationFields = "{requestId state action workspaceId createdWorkspaceId}"

// Send exactly once. The normal read client can replay a POST after a 401.
func PrepareOrganizationChange(ctx context.Context, endpoint string, client interface {
	Do(context.Context, *http.Request) (*http.Response, error)
}, i OrganizationInput,
) (*OrganizationChange, error) {
	if !i.Valid() {
		return nil, ErrInvalidRequest
	}
	const op = "mutation CLIPrepareOrganization($input:CLIOrganizationChangeInput!){prepareCLIOrganizationChange(input:$input)" + organizationFields + "}"
	data, err := json.Marshal(map[string]any{"query": op, "variables": map[string]any{"input": i}})
	if err != nil {
		return nil, ErrInvalidRequest
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, ErrInvalidRequest
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	var out struct {
		Change *OrganizationChange `json:"prepareCLIOrganizationChange"`
	}
	if err = decodeGraphResponse(res, &out); err != nil {
		return nil, err
	}
	a := out.Change
	if a == nil || !ValidOrgRequestID(a.RequestID) || a.State != "pending" || a.WorkspaceID != i.WorkspaceID || a.Action != i.Action || a.CreatedWorkspaceID != "" {
		return nil, ErrInvalidResponse
	}
	return a, nil
}

func (r Reader) OrganizationStatus(ctx context.Context, id string) (*OrganizationChange, error) {
	if !ValidOrgRequestID(id) {
		return nil, ErrInvalidRequest
	}
	const op = "query CLIOrganizationStatus($id:String!){getCLIOrganizationChange(requestId:$id)" + organizationFields + "}"
	var out struct {
		Change *OrganizationChange `json:"getCLIOrganizationChange"`
	}
	if err := r.read(ctx, op, map[string]string{"id": id}, &out); err != nil {
		return nil, err
	}
	a := out.Change
	if a == nil || a.RequestID != id || !ValidThreadReadID(a.WorkspaceID) || !ValidThreadReadID(a.Action) || a.CreatedWorkspaceID != "" && !ValidThreadReadID(a.CreatedWorkspaceID) {
		return nil, ErrInvalidResponse
	}
	switch a.State {
	case "pending", "applied", "declined", "executing", "unknown":
		return a, nil
	}
	return nil, ErrInvalidResponse
}
