package userapi

import "context"

// Select only branch metadata. The same read-scope resolver enforces current
// access for keys, legacy team-owned IDs and workspace-owned v2 locators.
const branchQuery = `query RiidoCLIWorkBranch($componentId:String!,$teamId:String,$workspaceId:String,$version:Int!){
 getComponentReadScope(componentId:$componentId,teamId:$teamId,workspaceId:$workspaceId,locatorVersion:$version){
  rootId teamId workspaceId works{id kind summary{id branchName}}
 }
}`

func (r Reader) Branch(ctx context.Context, id string, team *string, workspace *string, version int) (string, error) {
	var data struct {
		Scope *struct {
			RootID      string
			TeamID      *string
			WorkspaceID *string
			Works       []struct {
				ID      string
				Kind    string
				Summary *ReadResourceSummary
			}
		} `json:"getComponentReadScope"`
	}
	vars := map[string]any{"componentId": id, "teamId": team, "workspaceId": workspace, "version": version}
	if err := r.read(ctx, branchQuery, vars, &data); err != nil {
		return "", err
	}
	scope := data.Scope
	if scope == nil || scope.RootID != id || !sameLocatorTeam(team, scope.TeamID) || (workspace != nil && !sameLocatorTeam(workspace, scope.WorkspaceID)) {
		return "", ErrInvalidResponse
	}
	for _, work := range scope.Works {
		if work.ID != id || work.Kind != "component" {
			continue
		}
		if work.Summary == nil || work.Summary.ID != id {
			return "", ErrInvalidResponse
		}
		if work.Summary.BranchName == nil || *work.Summary.BranchName == "" {
			return "", ErrNotFound
		}
		return *work.Summary.BranchName, nil
	}
	return "", ErrInvalidResponse
}
