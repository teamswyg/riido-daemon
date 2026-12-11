package userapi

import (
	"context"
	"strings"
	"time"
)

type TeamMeetingRequest struct {
	MeetingID   *string `json:"meetingId"`
	WorkspaceID string  `json:"workspace"`
	TeamID      string  `json:"team"`
	Query       string  `json:"query"`
	From        *string `json:"from"`
	Until       *string `json:"until"`
	Page        int     `json:"page"`
	Limit       int     `json:"limit"`
}

func (q TeamMeetingRequest) Valid() bool {
	if strings.TrimSpace(q.WorkspaceID) == "" || strings.TrimSpace(q.TeamID) == "" || len(q.Query) > 512 || q.Page < 1 || q.Page > 2147483647 || q.Limit < 1 || q.Limit > 100 {
		return false
	}
	for _, v := range []*string{q.From, q.Until} {
		if v != nil {
			if _, err := time.Parse(time.DateOnly, *v); err != nil {
				return false
			}
		}
	}
	return q.From == nil || q.Until == nil || *q.From <= *q.Until
}

type TeamMeetingItem struct {
	UpdatedAt string     `json:"updatedAt"`
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	StartTime *time.Time `json:"startTime"`
	EndTime   *time.Time `json:"endTime"`
}
type TeamMeetingPage struct {
	Items    []TeamMeetingItem `json:"items"`
	NextPage *int              `json:"nextPage"`
}

func (r Reader) TeamMeetings(ctx context.Context, q TeamMeetingRequest) (TeamMeetingPage, error) {
	if !q.Valid() {
		return TeamMeetingPage{}, ErrInvalidRequest
	}
	const query = `query RiidoCLITeamMeetings($workspace:String!,$team:String!,$query:String!,$meetingId:String,$from:String,$until:String,$page:Int!,$limit:Int!){getCLIMeetingList(workspaceId:$workspace,teamId:$team,query:$query,meetingId:$meetingId,from:$from,until:$until,page:$page,limit:$limit){items{id title updatedAt startTime endTime} nextPage}}`
	var data struct {
		Page *TeamMeetingPage `json:"getCLIMeetingList"`
	}
	if err := r.read(ctx, query, q, &data); err != nil {
		return TeamMeetingPage{}, err
	}
	if data.Page == nil || data.Page.Items == nil || len(data.Page.Items) > q.Limit || (data.Page.NextPage != nil && (*data.Page.NextPage != q.Page+1 || len(data.Page.Items) != q.Limit)) {
		return TeamMeetingPage{}, ErrInvalidResponse
	}
	seen := make(map[string]bool, len(data.Page.Items))
	for _, item := range data.Page.Items {
		if item.ID == "" || seen[item.ID] {
			return TeamMeetingPage{}, ErrInvalidResponse
		}
		seen[item.ID] = true
	}
	return *data.Page, nil
}
