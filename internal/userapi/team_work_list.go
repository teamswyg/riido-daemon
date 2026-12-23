package userapi

import (
	"cmp"
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const teamWorkListQuery = `query RiidoCLITeamWork($workspaceId:String!,$teamId:String!,$mine:Boolean!,$memberId:String,$statusId:String,$labelId:String,$limit:Int!,$cursor:String){
 getCLIWorkList(workspaceId:$workspaceId,teamId:$teamId,mine:$mine,memberId:$memberId,statusId:$statusId,labelId:$labelId,limit:$limit,cursor:$cursor){workspaceId teamId items{id key title componentType statusId statusName} nextCursor}
}`

// Keep the original query for old servers until a new option is requested.
const filteredTeamWorkListQuery = `query RiidoCLIFilteredTeamWork($workspaceId:String!,$teamId:String!,$mine:Boolean!,$memberId:String,$statusId:String,$labelId:String,$limit:Int!,$cursor:String,$projectId:String,$startFrom:String,$startBefore:String,$dueFrom:String,$dueBefore:String,$sort:String){
 getCLIWorkList(workspaceId:$workspaceId,teamId:$teamId,mine:$mine,memberId:$memberId,statusId:$statusId,labelId:$labelId,limit:$limit,cursor:$cursor,projectId:$projectId,startFrom:$startFrom,startBefore:$startBefore,dueFrom:$dueFrom,dueBefore:$dueBefore,sort:$sort){workspaceId teamId items{id key title componentType statusId statusName startDate endDate} nextCursor}
}`

const scopedTeamWorkListQuery = `query RiidoCLIFilteredTeamWork($workspaceId:String!,$teamId:String!,$mine:Boolean!,$memberId:String,$statusId:String,$labelId:String,$limit:Int!,$cursor:String,$projectId:String,$startFrom:String,$startBefore:String,$dueFrom:String,$dueBefore:String,$sort:String,$archived:Boolean! = false,$sprintId:String,$query:String){
 getCLIWorkList(workspaceId:$workspaceId,teamId:$teamId,mine:$mine,memberId:$memberId,statusId:$statusId,labelId:$labelId,limit:$limit,cursor:$cursor,projectId:$projectId,startFrom:$startFrom,startBefore:$startBefore,dueFrom:$dueFrom,dueBefore:$dueBefore,sort:$sort,archived:$archived,sprintId:$sprintId,query:$query){workspaceId teamId items{id key title componentType statusId statusName startDate endDate} nextCursor}
}`

var (
	teamWorkID     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	teamDateCursor = regexp.MustCompile(`^work-list\.v2\.[A-Za-z0-9_-]{43}\.(_|-?[0-9]{1,18})\.([A-Za-z0-9_-]{1,64})$`)
	teamWorkCursor = regexp.MustCompile(`^work-list\.v1\.[A-Za-z0-9_-]{43}\.[A-Za-z0-9_-]{1,64}$`)
)

type TeamWorkListRequest struct {
	Archived    bool   `json:"archived,omitempty"`
	SprintID    string `json:"sprintId,omitempty"`
	Query       string `json:"query,omitempty"`
	WorkspaceID string `json:"workspaceId"`
	TeamID      string `json:"teamId"`
	Mine        bool   `json:"mine"`
	MemberID    string `json:"memberId,omitempty"`
	StatusID    string `json:"statusId,omitempty"`
	LabelID     string `json:"labelId,omitempty"`
	Limit       int    `json:"limit"`
	Cursor      string `json:"cursor,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
	StartFrom   string `json:"startFrom,omitempty"`
	StartBefore string `json:"startBefore,omitempty"`
	DueFrom     string `json:"dueFrom,omitempty"`
	DueBefore   string `json:"dueBefore,omitempty"`
	Sort        string `json:"sort,omitempty"`
}

func (q TeamWorkListRequest) Valid() bool {
	if !utf8.ValidString(q.Query) || strings.IndexByte(q.Query, 0) >= 0 || !teamWorkID.MatchString(q.WorkspaceID) || !teamWorkID.MatchString(q.TeamID) || q.Limit < 1 || q.Limit > 100 {
		return false
	}
	for _, value := range []string{q.MemberID, q.StatusID, q.LabelID, q.ProjectID, q.SprintID} {
		if value != "" && !teamWorkID.MatchString(value) {
			return false
		}
	}
	switch q.Sort {
	case "", "id", "start-asc", "start-desc", "due-asc", "due-desc":
	default:
		return false
	}
	for _, pair := range [][2]string{{q.StartFrom, q.StartBefore}, {q.DueFrom, q.DueBefore}} {
		for _, bound := range pair {
			if bound == "" {
				continue
			}
			t, err := time.Parse(time.RFC3339, bound)
			if err != nil || t.Year() < 1 || t.UTC().Format(time.RFC3339) != bound {
				return false
			}
		}
		if pair[0] != "" && pair[1] != "" && pair[0] >= pair[1] {
			return false
		}
	}
	_, _, ok := q.cursorPosition(q.Cursor)
	return q.Cursor == "" || ok
}

type TeamWorkListItem struct {
	ID            string     `json:"id"`
	Key           string     `json:"key"`
	Title         string     `json:"title"`
	ComponentType string     `json:"componentType"`
	StatusID      *string    `json:"statusId"`
	StatusName    *string    `json:"statusName"`
	StartDate     *time.Time `json:"startDate,omitempty"`
	EndDate       *time.Time `json:"endDate,omitempty"`
}

type TeamWorkListPage struct {
	WorkspaceID string             `json:"workspaceId"`
	TeamID      string             `json:"teamId"`
	Items       []TeamWorkListItem `json:"items"`
	NextCursor  *string            `json:"nextCursor"`
}

type workListPosition struct {
	id    string
	stamp *time.Time
}

func (q TeamWorkListRequest) dateSorted() bool { return q.Sort != "" && q.Sort != "id" }

func (q TeamWorkListRequest) cursorPosition(cursor string) (string, workListPosition, bool) {
	var pos workListPosition
	if !q.dateSorted() {
		if !teamWorkCursor.MatchString(cursor) {
			return "", pos, false
		}
		i := strings.LastIndexByte(cursor, '.') + 1
		pos.id = cursor[i:]
		return cursor[:i], pos, true
	}
	parts := teamDateCursor.FindStringSubmatch(cursor)
	if parts == nil {
		return "", pos, false
	}
	pos.id = parts[2]
	if parts[1] != "_" {
		n, err := strconv.ParseInt(parts[1], 10, 64)
		stamp := time.UnixMicro(n).UTC()
		if err != nil || strconv.FormatInt(n, 10) != parts[1] || stamp.Year() < 1 || stamp.Year() > 9999 {
			return "", pos, false
		}
		pos.stamp = &stamp
	}
	return strings.TrimSuffix(cursor, parts[1]+"."+parts[2]), pos, true
}

func (p workListPosition) compare(next workListPosition, descending bool) int {
	switch {
	case p.stamp != nil && next.stamp == nil:
		return -1
	case p.stamp == nil && next.stamp != nil:
		return 1
	case p.stamp != nil && next.stamp != nil:
		order := p.stamp.Compare(*next.stamp)
		if descending {
			order = -order
		}
		if order != 0 {
			return order
		}
	}
	return cmp.Compare(p.id, next.id)
}

func withinWorkListRange(stamp *time.Time, from, before string) bool {
	if from == "" && before == "" {
		return true
	}
	if stamp == nil {
		return false
	}
	// Bounds have second precision; timestamps retain microseconds for sorting.
	second := stamp.UTC().Format(time.RFC3339)
	return (from == "" || second >= from) && (before == "" || second < before)
}

func (r Reader) TeamWorkList(ctx context.Context, q TeamWorkListRequest) (*TeamWorkListPage, error) {
	if !q.Valid() {
		return nil, ErrInvalidRequest
	}
	var data struct {
		Page *TeamWorkListPage `json:"getCLIWorkList"`
	}
	query := teamWorkListQuery
	if q.ProjectID != "" || q.StartFrom != "" || q.StartBefore != "" || q.DueFrom != "" || q.DueBefore != "" || q.dateSorted() {
		query = filteredTeamWorkListQuery
	}
	if q.SprintID != "" || q.Archived || q.Query != "" {
		query = scopedTeamWorkListQuery
	}
	if err := r.read(ctx, query, q, &data); err != nil {
		return nil, err
	}
	p := data.Page
	if p == nil || p.TeamID != q.TeamID || p.WorkspaceID != q.WorkspaceID || p.Items == nil || len(p.Items) > q.Limit {
		return nil, ErrInvalidResponse
	}
	prefix, last, _ := q.cursorPosition(q.Cursor)
	descending := strings.HasSuffix(q.Sort, "-desc")
	seen := make(map[string]bool, len(p.Items))
	for _, item := range p.Items {
		current := workListPosition{id: item.ID}
		switch q.Sort {
		case "due-asc", "due-desc":
			current.stamp = item.EndDate
		case "start-asc", "start-desc":
			current.stamp = item.StartDate
		}
		if !teamWorkID.MatchString(item.ID) || seen[item.ID] || (last.id != "" && last.compare(current, descending) >= 0) ||
			(item.ComponentType != "task" && item.ComponentType != "subtask") || !withinWorkListRange(item.StartDate, q.StartFrom, q.StartBefore) ||
			!withinWorkListRange(item.EndDate, q.DueFrom, q.DueBefore) {
			return nil, ErrInvalidResponse
		}
		seen[item.ID] = true
		last = current
	}
	if p.NextCursor != nil {
		nextPrefix, boundary, ok := q.cursorPosition(*p.NextCursor)
		if !ok || len(p.Items) != q.Limit || last.compare(boundary, descending) != 0 || (prefix != "" && nextPrefix != prefix) {
			return nil, ErrInvalidResponse
		}
	}
	return p, nil
}
