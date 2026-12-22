package userapi

import "context"

type OrgAccess struct {
	WorkspaceID   string  `json:"workspaceId"`
	WorkspaceRole string  `json:"workspaceRole"`
	TeamID        *string `json:"teamId"`
	TeamRole      *string `json:"teamRole"`
}

func (r Reader) OrgAccess(ctx context.Context, workspace, team string) (*OrgAccess, error) {
	if !ValidThreadReadID(workspace) || team != "" && !ValidThreadReadID(team) {
		return nil, ErrInvalidRequest
	}
	var requestedTeam *string
	if team != "" {
		requestedTeam = &team
	}
	var result struct {
		Access *OrgAccess `json:"getCLIOrganizationAccess"`
	}
	const op = "query CLIOrganizationAccess($workspace:String!,$team:String){getCLIOrganizationAccess(workspaceId:$workspace,teamId:$team){workspaceId workspaceRole teamId teamRole}}"
	if err := r.read(ctx, op, map[string]any{"workspace": workspace, "team": requestedTeam}, &result); err != nil {
		return nil, err
	}
	v := result.Access
	if v == nil || v.WorkspaceID != workspace || v.WorkspaceRole == "" || (v.TeamID == nil) != (requestedTeam == nil) || (v.TeamRole == nil) != (requestedTeam == nil) {
		return nil, ErrInvalidResponse
	}
	if requestedTeam != nil && (*v.TeamID != team || *v.TeamRole == "") {
		return nil, ErrInvalidResponse
	}
	if v.WorkspaceRole != "admin" && (v.TeamRole == nil || *v.TeamRole != "admin") {
		return nil, ErrInvalidResponse
	}
	return v, nil
}
