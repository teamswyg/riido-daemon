package userapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

type InspectRequest struct {
	Urgents                                                      []string
	Importances                                                  []int
	Section, Query, OrderBy, KnownDigest, View                   string
	Archived                                                     bool
	MemberIDs, LabelIDs, StatusIDs, ProjectIDs                   []string
	Kind, WorkspaceID, TeamID, ID, ChangeType, Start, End, Order string
	Page, Limit                                                  int
}

func (q InspectRequest) Valid() bool {
	if !teamWorkID.MatchString(q.WorkspaceID) || q.TeamID != "" && !teamWorkID.MatchString(q.TeamID) {
		return false
	}
	switch q.Kind {
	case "browse":
		return q.validBrowse()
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
	case "browse":
		vars = map[string]any{"urgents": q.Urgents, "importances": q.Importances, "ws": q.WorkspaceID, "tm": q.TeamID, "kind": q.ChangeType, "section": q.Section, "query": q.Query, "members": q.MemberIDs, "statuses": q.StatusIDs, "labels": q.LabelIDs, "projects": q.ProjectIDs, "archived": q.Archived, "order": q.OrderBy, "dir": q.Order, "page": q.Page, "limit": q.Limit}
		query = `query CLIBrowse($urgents:[String!],$importances:[Int!],$ws:String!,$tm:String!,$kind:String!,$section:String!,$query:String!,$members:[String!]!,$statuses:[String!]!,$labels:[String!]!,$projects:[String!]!,$archived:Boolean!,$order:String!,$dir:String!,$page:Int!,$limit:Int!){result:getCLIBrowse(urgents:$urgents,importances:$importances,workspaceId:$ws,teamId:$tm,kind:$kind,sectionId:$section,query:$query,memberIds:$members,statusIds:$statuses,labelIds:$labels,projectIds:$projects,archived:$archived,orderBy:$order,direction:$dir,page:$page,limit:$limit)}`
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
	if q.Kind == "browse" {
		return q.browsePage(data.Result)
	}
	return data.Result, nil
}

func (q InspectRequest) validBrowse() bool {
	if q.View != "" && q.View != "compact" && q.View != "full" {
		return false
	}
	if q.KnownDigest != "" {
		if b, e := hex.DecodeString(q.KnownDigest); e != nil || len(b) != sha256.Size {
			return false
		}
	}

	if !teamWorkID.MatchString(q.WorkspaceID) || q.Limit < 1 || q.Limit > 100 || q.Page < 1 || q.Page > 2147483647/q.Limit || len(q.Query) > 512 || strings.IndexByte(q.Query, 0) >= 0 || (q.Order != "ASC" && q.Order != "DESC") {
		return false
	}
	if len(q.Urgents) > 4 || len(q.Importances) > 6 || len(q.Urgents)+len(q.Importances) > 0 && q.ChangeType != "backlog" {
		return false
	}
	for _, u := range q.Urgents {
		if !slices.Contains([]string{"low", "medium", "high", "critical"}, u) {
			return false
		}
	}
	for _, i := range q.Importances {
		if i < 0 || i > 5 {
			return false
		}
	}
	for _, ids := range [][]string{q.MemberIDs, q.LabelIDs, q.StatusIDs, q.ProjectIDs} {
		if len(ids) > 100 {
			return false
		}
		for i, id := range ids {
			if !teamWorkID.MatchString(id) || slices.Contains(ids[:i], id) {
				return false
			}
		}
	}
	if q.ChangeType == "backlog" {
		return teamWorkID.MatchString(q.TeamID) && teamWorkID.MatchString(q.Section) && !q.Archived && len(q.StatusIDs)+len(q.ProjectIDs) == 0 && slices.Contains([]string{"", "backlogOrder", "assignee", "votes", "urgent", "createdAt", "title", "importance", "expectedStartingDate", "startDate"}, q.OrderBy)
	}
	if q.Section != "" || !slices.Contains([]string{"", "endDate", "totalPriorityScore", "status", "membersCount"}, q.OrderBy) {
		return false
	}
	switch q.ChangeType {
	case "task", "subtask":
		return teamWorkID.MatchString(q.TeamID)
	case "project", "milestone":
		return q.TeamID == "" && len(q.StatusIDs) == 0
	}
	return false
}

func (q InspectRequest) browsePage(data json.RawMessage) (json.RawMessage, error) {
	var page struct {
		Page      int              `json:"page"`
		Total     *int             `json:"total,omitempty"`
		Items     []map[string]any `json:"items,omitempty"`
		NextPage  *int             `json:"nextPage"`
		Digest    string           `json:"digest"`
		Unchanged bool             `json:"unchanged"`
	}
	if json.Unmarshal(data, &page) != nil || page.Page != q.Page || page.Items == nil || len(page.Items) > q.Limit || page.NextPage != nil && *page.NextPage != q.Page+1 {
		return nil, ErrInvalidResponse
	}
	seen := map[string]bool{}
	for _, item := range page.Items {
		id, _ := item["id"].(string)
		if !teamWorkID.MatchString(id) || seen[id] || item["componentType"] != q.ChangeType {
			return nil, ErrInvalidResponse
		}
		seen[id] = true
		if q.View == "compact" {
			for k := range item {
				if !slices.Contains([]string{"id", "title", "componentType", "keyNumber", "status", "updatedAt"}, k) {
					delete(item, k)
				}
			}
		}
	}
	scope := q
	scope.KnownDigest = ""
	b, err := json.Marshal([]any{scope, page})
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(b)
	page.Digest = hex.EncodeToString(digest[:])
	if page.Digest == q.KnownDigest {
		page.Unchanged = true
		page.Items = nil
	}
	if len(page.Items) == 0 && !page.Unchanged {
		return json.Marshal(map[string]any{"page": page.Page, "total": page.Total, "items": []any{}, "nextPage": page.NextPage, "unchanged": false, "digest": page.Digest})
	}
	return json.Marshal(page)
}
