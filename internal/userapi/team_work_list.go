package userapi

import (
	"context"
	"regexp"
	"strings"
)

const teamWorkListQuery = `query RiidoCLITeamWork($workspaceId:String!,$teamId:String!,$mine:Boolean!,$memberId:String,$statusId:String,$labelId:String,$limit:Int!,$cursor:String){
 getCLIWorkList(workspaceId:$workspaceId,teamId:$teamId,mine:$mine,memberId:$memberId,statusId:$statusId,labelId:$labelId,limit:$limit,cursor:$cursor){workspaceId teamId items{id key title componentType statusId statusName} nextCursor}
}`

var (
	teamWorkID     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	teamWorkCursor = regexp.MustCompile(`^work-list\.v1\.[A-Za-z0-9_-]{43}\.[A-Za-z0-9_-]{1,64}$`)
)

type TeamWorkListRequest struct {
	WorkspaceID string `json:"workspaceId"`
	TeamID      string `json:"teamId"`
	Mine        bool   `json:"mine"`
	MemberID    string `json:"memberId,omitempty"`
	StatusID    string `json:"statusId,omitempty"`
	LabelID     string `json:"labelId,omitempty"`
	Limit       int    `json:"limit"`
	Cursor      string `json:"cursor,omitempty"`
}

func (q TeamWorkListRequest) Valid() bool {
	if !teamWorkID.MatchString(q.WorkspaceID) || !teamWorkID.MatchString(q.TeamID) || q.Limit < 1 || q.Limit > 100 || q.Cursor != "" && !teamWorkCursor.MatchString(q.Cursor) {
		return false
	}
	for _, value := range []string{q.MemberID, q.StatusID, q.LabelID} {
		if value != "" && !teamWorkID.MatchString(value) {
			return false
		}
	}
	return true
}

type TeamWorkListItem struct {
	ID            string  `json:"id"`
	Key           string  `json:"key"`
	Title         string  `json:"title"`
	ComponentType string  `json:"componentType"`
	StatusID      *string `json:"statusId"`
	StatusName    *string `json:"statusName"`
}

type TeamWorkListPage struct {
	WorkspaceID string             `json:"workspaceId"`
	TeamID      string             `json:"teamId"`
	Items       []TeamWorkListItem `json:"items"`
	NextCursor  *string            `json:"nextCursor"`
}

func (r Reader) TeamWorkList(ctx context.Context, q TeamWorkListRequest) (*TeamWorkListPage, error) {
	if !q.Valid() {
		return nil, ErrInvalidRequest
	}
	var data struct {
		Page *TeamWorkListPage `json:"getCLIWorkList"`
	}
	if err := r.read(ctx, teamWorkListQuery, q, &data); err != nil {
		return nil, err
	}
	p := data.Page
	if p == nil || p.TeamID != q.TeamID || p.WorkspaceID != q.WorkspaceID || p.Items == nil || len(p.Items) > q.Limit {
		return nil, ErrInvalidResponse
	}
	if p.NextCursor != nil && (!teamWorkCursor.MatchString(*p.NextCursor) || *p.NextCursor == q.Cursor || len(p.Items) != q.Limit) {
		return nil, ErrInvalidResponse
	}
	last := ""
	prefix := ""
	if q.Cursor != "" {
		index := strings.LastIndexByte(q.Cursor, '.') + 1
		prefix, last = q.Cursor[:index], q.Cursor[index:]
	}
	for _, item := range p.Items {
		if !teamWorkID.MatchString(item.ID) || item.ID <= last || item.ComponentType != "task" && item.ComponentType != "subtask" {
			return nil, ErrInvalidResponse
		}
		last = item.ID
	}
	if p.NextCursor != nil && (!strings.HasSuffix(*p.NextCursor, "."+last) || !strings.HasPrefix(*p.NextCursor, prefix)) {
		return nil, ErrInvalidResponse
	}
	return p, nil
}
