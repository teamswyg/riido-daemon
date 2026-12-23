package userapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type InspectRequest struct {
	IncludeArchived, GetDocument                                 bool
	Urgents                                                      []string
	Importances                                                  []int
	Section, Query, OrderBy, KnownDigest, View                   string
	Archived                                                     bool
	MemberIDs, LabelIDs, StatusIDs, ProjectIDs                   []string
	Kind, WorkspaceID, TeamID, ID, ChangeType, Start, End, Order string
	Page, Limit                                                  int
}

func (q InspectRequest) Valid() bool {
	if q.IncludeArchived && (q.Kind != "browse" || q.Archived || (q.ChangeType != "project" && q.ChangeType != "milestone")) {
		return false
	}
	if q.GetDocument && q.Kind != "backlog" {
		return false
	}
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
	if q.Kind == "browse" && q.Limit > 100 {
		return r.largeBrowse(ctx, q)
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
		if q.View == "full" {
			query = strings.Replace(query, "getCLIBrowse(", "getCLIBrowse(full:true,", 1)
		}
		if q.IncludeArchived {
			query = strings.Replace(query, "getCLIBrowse(", "getCLIBrowse(includeArchived:true,", 1)
		}
	case "workspace-members":
		query = `query CLIWorkspaceMembers($ws:String!){result:getCLIWorkspaceMembers(workspaceId:$ws)}`
	case "priorities":
		query = `query CLIWorkPriorities($ws:String!,$tm:String,$id:String!){result:getCLIWorkPriorities(workspaceId:$ws,teamId:$tm,componentId:$id)}`
	case "backlog":
		query = `query CLIBacklog($ws:String!,$tm:String!,$id:String!){result:getCLIBacklog(workspaceId:$ws,teamId:$tm,backlogId:$id)}`
		if q.GetDocument {
			query = strings.Replace(query, "getCLIBacklog(", "getCLIBacklog(getDocument:true,", 1)
		}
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

	if !teamWorkID.MatchString(q.WorkspaceID) || q.Limit < 1 || q.Page < 1 || q.Page > 2147483647/q.Limit || !utf8.ValidString(q.Query) || strings.IndexByte(q.Query, 0) >= 0 || (q.Order != "ASC" && q.Order != "DESC") {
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
		seen := make(map[string]bool, len(ids))
		for _, id := range ids {
			if !teamWorkID.MatchString(id) || seen[id] {
				return false
			}
			seen[id] = true
		}
	}
	if q.ChangeType == "backlog" {
		return teamWorkID.MatchString(q.TeamID) && teamWorkID.MatchString(q.Section) && !q.Archived && len(q.StatusIDs)+len(q.ProjectIDs) == 0 && slices.Contains([]string{"", "backlogOrder", "assignee", "votes", "urgent", "createdAt", "title", "importance", "expectedStartingDate", "startDate"}, q.OrderBy)
	}
	completion := q.ChangeType == "hierarchy" && !q.Archived && q.OrderBy == "projectCompletionRate"
	if q.Section != "" || !completion && !slices.Contains([]string{"", "endDate", "totalPriorityScore", "status", "membersCount"}, q.OrderBy) {
		return false
	}
	switch q.ChangeType {
	case "hierarchy":
		if q.Archived {
			// The native archive has a fixed order and only project, member and text filters.
			return (q.TeamID == "" || teamWorkID.MatchString(q.TeamID)) && q.OrderBy == "" && q.Order == "DESC" && len(q.LabelIDs)+len(q.StatusIDs) == 0
		}
		return teamWorkID.MatchString(q.TeamID)
	case "task", "subtask":
		return teamWorkID.MatchString(q.TeamID)
	case "project", "milestone":
		return q.TeamID == "" && len(q.StatusIDs) == 0
	}
	return false
}

func (q InspectRequest) workspaceArchive() bool {
	return q.ChangeType == "hierarchy" && q.Archived && q.TeamID == ""
}

func (q InspectRequest) browsePage(data json.RawMessage) (json.RawMessage, error) {
	var page struct {
		Limit     int              `json:"limit,omitempty"`
		PageInfo  map[string]any   `json:"page_info,omitempty"`
		Meta      json.RawMessage  `json:"meta,omitempty"`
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
	for i, item := range page.Items {
		id, _ := item["id"].(string)
		if !teamWorkID.MatchString(id) || seen[id] || (q.ChangeType != "hierarchy" && item["componentType"] != q.ChangeType) {
			return nil, ErrInvalidResponse
		}
		// Only the team archive can contain unarchived ancestors.
		if q.workspaceArchive() && (item["isArchived"] != true || (item["componentType"] != "project" && item["componentType"] != "milestone")) {
			return nil, ErrInvalidResponse
		}
		seen[id] = true
		if q.View == "compact" && q.ChangeType == "hierarchy" {
			page.Items[i] = compactHierarchy(item)
		} else if q.View == "compact" {
			for k := range item {
				if q.Archived && (k == "archivedDate" || k == "isArchived") {
					continue
				}
				if !slices.Contains([]string{"id", "title", "componentType", "keyNumber", "status", "updatedAt"}, k) {
					delete(item, k)
				}
			}
		}
	}
	page.PageInfo = q.pageInfo(data, page.Meta, len(page.Items))
	scope := q
	scope.KnownDigest = ""
	b, err := json.Marshal([]any{scope, page})
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(b)
	page.Digest = hex.EncodeToString(digest[:])
	if page.Digest == q.KnownDigest {
		page.PageInfo = nil
		page.Unchanged = true
		page.Items = nil
	}
	if len(page.Items) == 0 && !page.Unchanged {
		empty := map[string]any{"page_info": page.PageInfo, "page": page.Page, "total": page.Total, "items": []any{}, "nextPage": page.NextPage, "unchanged": false, "digest": page.Digest}
		if page.Meta != nil {
			empty["meta"] = page.Meta
		}
		if page.Limit > 0 {
			empty["limit"] = page.Limit
		}
		return json.Marshal(empty)
	}
	return json.Marshal(page)
}

// The protected CLI transport reads at most 100 rows per call. A requested
// window may start in the middle of a transport page.
func (r Reader) largeBrowse(ctx context.Context, q InspectRequest) (json.RawMessage, error) {
	from := (q.Page - 1) * q.Limit
	sub := q
	sub.KnownDigest = ""
	if sub.View == "compact" {
		sub.View = ""
	}
	sub.Page = from/100 + 1
	sub.Limit = 100
	items := []map[string]any{}
	total := -1
	for {
		raw, err := r.Inspect(ctx, sub)
		if err != nil {
			return nil, err
		}
		var part struct {
			Items    []map[string]any
			Total    *int
			NextPage *int
		}
		if json.Unmarshal(raw, &part) != nil || part.Total == nil || *part.Total < 0 || part.Items == nil {
			return nil, ErrInvalidResponse
		}
		if total >= 0 && total != *part.Total {
			return nil, ErrInvalidResponse
		}
		total = *part.Total
		rows := part.Items
		if len(items) == 0 {
			rows = rows[min(from%100, len(rows)):]
		}
		items = append(items, rows[:min(len(rows), q.Limit-len(items))]...)
		if len(items) == q.Limit || part.NextPage == nil {
			break
		}
		if len(part.Items) != 100 {
			return nil, ErrInvalidResponse
		}
		sub.Page++
	}
	if len(items) != min(q.Limit, max(0, total-from)) {
		return nil, ErrInvalidResponse
	}
	var prev, next *int
	if from+q.Limit < total {
		n := q.Page + 1
		next = &n
	}
	if q.Page > 1 {
		n := q.Page - 1
		prev = &n
	}
	last := (total + q.Limit - 1) / q.Limit
	if q.workspaceArchive() {
		last = max(1, last)
	}
	meta := map[string]any{"currentPage": q.Page, "nextPage": next, "prevPage": prev, "lastPage": last, "total": total}
	raw, err := json.Marshal(map[string]any{"items": items, "meta": meta, "nextPage": next, "total": total, "page": q.Page, "limit": q.Limit})
	if err != nil {
		return nil, err
	}
	return q.browsePage(raw)
}
