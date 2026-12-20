package userapi

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

type InspectRequest struct {
	Kind, WorkspaceID, TeamID, ID, ChangeType, Start, End, Order string
	Page, Limit                                                  int
}

func (q InspectRequest) Valid() bool {
	if !teamWorkID.MatchString(q.WorkspaceID) || q.TeamID != "" && !teamWorkID.MatchString(q.TeamID) {
		return false
	}
	switch q.Kind {
	case "workspace-members":
		return q.TeamID == "" && q.ID == ""
	case "priorities":
		return teamWorkID.MatchString(q.ID)
	case "backlog":
		return q.TeamID != "" && teamWorkID.MatchString(q.ID)
	case "changes":
		if q.TeamID == "" || q.ID != "" || q.Page < 1 || q.Limit < 1 || q.Limit > 100 || q.Page > 2147483647/q.Limit || q.Order != "ASC" && q.Order != "DESC" || q.ChangeType != "" && q.ChangeType != "deleted" && q.ChangeType != "period_changed" {
			return false
		}
		for _, d := range []string{q.Start, q.End} {
			if d != "" {
				if _, err := time.Parse(time.DateOnly, d); err != nil {
					if _, err = time.Parse(time.RFC3339, d); err != nil {
						return false
					}
				}
			}
		}
		return true
	}
	return false
}

func (r Reader) Inspect(ctx context.Context, q InspectRequest) (json.RawMessage, error) {
	if !q.Valid() {
		return nil, ErrInvalidRequest
	}
	vars := map[string]any{"ws": q.WorkspaceID}
	if q.TeamID != "" {
		vars["tm"] = q.TeamID
	}
	if q.ID != "" {
		vars["id"] = q.ID
	}
	var query string
	switch q.Kind {
	case "workspace-members":
		query = `query CLIWorkspaceMembers($ws:String!){result:getCLIWorkspaceMembers(workspaceId:$ws)}`
	case "priorities":
		query = `query CLIWorkPriorities($ws:String!,$tm:String,$id:String!){result:getCLIWorkPriorities(workspaceId:$ws,teamId:$tm,componentId:$id)}`
	case "backlog":
		query = `query CLIBacklog($ws:String!,$tm:String!,$id:String!){result:getCLIBacklog(workspaceId:$ws,teamId:$tm,backlogId:$id)}`
	case "changes":
		vars["kind"], vars["start"], vars["end"], vars["order"], vars["page"], vars["limit"] = q.ChangeType, q.Start, q.End, q.Order, q.Page, q.Limit
		query = `query CLITeamChanges($ws:String!,$tm:String!,$kind:String!,$start:String!,$end:String!,$order:String!,$page:Int!,$limit:Int!){result:getCLITeamChanges(workspaceId:$ws,teamId:$tm,changeType:$kind,start:$start,end:$end,order:$order,page:$page,limit:$limit)}`
	}
	var data struct {
		Result json.RawMessage `json:"result"`
	}
	if err := r.read(ctx, query, vars, &data); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(strings.TrimSpace(string(data.Result)), "{") {
		return nil, ErrInvalidResponse
	}
	return data.Result, nil
}
