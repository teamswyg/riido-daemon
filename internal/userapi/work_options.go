package userapi

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"
)

const workOptionsQuery = `query RiidoCLIWorkOptions($workspaceId:String!,$teamId:String,$kind:String!,$page:Int!,$limit:Int!){
 getCLIWorkOptions(workspaceId:$workspaceId,teamId:$teamId,kind:$kind,page:$page,limit:$limit){workspaceId teamId kind page nextPage items{id name}}
}`

type WorkOptionsRequest struct {
	Summary       bool   `json:"-"`
	Full          bool   `json:"-"`
	WithUpdatedAt bool   `json:"-"`
	WorkspaceID   string `json:"workspaceId"`
	TeamID        string `json:"teamId,omitempty"`
	Kind          string `json:"kind"`
	Page          int    `json:"page"`
	Limit         int    `json:"limit"`
}

func (q WorkOptionsRequest) Valid() bool {
	if !teamWorkID.MatchString(q.WorkspaceID) || q.Limit < 1 || q.Limit > 100 || q.Page < 1 || q.Page > math.MaxInt32/q.Limit {
		return false
	}
	if q.WithUpdatedAt && q.Kind != "projects" && q.Kind != "milestones" {
		return false
	}
	switch q.Kind {
	case "teams", "project-teams", "projects", "milestones":
		return q.TeamID == ""
	case "members", "statuses", "task-templates", "removed-labels", "labels", "priorities", "estimates":
		return teamWorkID.MatchString(q.TeamID)
	default:
		return false
	}
}

type WorkOption struct {
	MemberCount       *int            `json:"memberCount,omitempty"`
	ActiveMemberCount *int            `json:"activeMemberCount,omitempty"`
	Details           json.RawMessage `json:"details,omitempty"`
	Members           *[]WorkOption   `json:"members,omitempty"`
	UpdatedAt         *string         `json:"updatedAt,omitempty"`
	IsArchived        *bool           `json:"isArchived,omitempty"`
	ID                string          `json:"id"`
	Name              string          `json:"name"`
}
type WorkOptionsPage struct {
	SourceCount *int            `json:"sourceCount,omitempty"`
	LabelRows   json.RawMessage `json:"labelRows,omitempty"`
	LabelGroups json.RawMessage `json:"labelGroups,omitempty"`
	WorkspaceID string          `json:"workspaceId"`
	TeamID      *string         `json:"teamId"`
	Kind        string          `json:"kind"`
	Page        int             `json:"page"`
	NextPage    *int            `json:"nextPage"`
	Items       []WorkOption    `json:"items"`
}

func (r Reader) WorkOptions(ctx context.Context, q WorkOptionsRequest) (*WorkOptionsPage, error) {
	if !q.Valid() {
		return nil, ErrInvalidRequest
	}
	var data struct {
		Page *WorkOptionsPage `json:"getCLIWorkOptions"`
	}
	query := workOptionsQuery
	if q.Full {
		query = strings.Replace(query, "getCLIWorkOptions(", "getCLIWorkOptions(full:true,", 1)
		query = strings.Replace(query, "items{id name}", "items{id name details}", 1)
		if q.Kind == "labels" || q.Kind == "removed-labels" {
			query = strings.Replace(query, "nextPage items", "nextPage labelGroups items", 1)
		}
	}
	if q.WithUpdatedAt {
		query = strings.Replace(query, "items{id name}", "items{id name updatedAt isArchived}", 1)
	}
	if q.Summary {
		fields := "sourceCount "
		if q.Kind == "labels" || q.Kind == "removed-labels" {
			fields += "labelRows "
		}
		query = strings.Replace(query, "nextPage ", "nextPage "+fields, 1)
		if q.Kind == "teams" {
			query = strings.Replace(query, "items{id name", "items{id name memberCount activeMemberCount", 1)
		}
	}
	if err := r.read(ctx, query, q, &data); err != nil {
		return nil, err
	}
	page := data.Page
	if page == nil || page.WorkspaceID != q.WorkspaceID || page.Kind != q.Kind || page.Page != q.Page || (page.TeamID != nil) != (q.TeamID != "") || page.TeamID != nil && *page.TeamID != q.TeamID || page.Items == nil || len(page.Items) > q.Limit {
		return nil, ErrInvalidResponse
	}
	if page.NextPage != nil && (*page.NextPage != q.Page+1 || len(page.Items) != q.Limit) {
		return nil, ErrInvalidResponse
	}
	seen := make(map[string]bool, len(page.Items))
	for _, item := range page.Items {
		if !teamWorkID.MatchString(item.ID) || seen[item.ID] {
			return nil, ErrInvalidResponse
		}
		if q.WithUpdatedAt {
			if item.UpdatedAt == nil || item.IsArchived == nil {
				return nil, ErrInvalidResponse
			}
			if _, err := time.Parse(time.RFC3339Nano, *item.UpdatedAt); err != nil {
				return nil, ErrInvalidResponse
			}
		}
		seen[item.ID] = true
	}
	return page, nil
}
