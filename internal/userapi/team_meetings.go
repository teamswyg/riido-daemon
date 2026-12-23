package userapi

import (
	"context"
	"strings"
	"time"
)

type TeamMeetingRequest struct {
	Calendar    bool    `json:"calendar,omitempty"`
	Full        bool    `json:"-"`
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
	if strings.TrimSpace(q.WorkspaceID) == "" || strings.TrimSpace(q.TeamID) == "" || len(q.Query) > 25<<20 || q.Page < 1 || q.Page > 2147483647 || q.Limit < 1 || q.Limit > 100 {
		return false
	}
	var bounds [2]*time.Time
	for i, val := range []*string{q.From, q.Until} {
		if val == nil {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, *val)
		if err != nil {
			t, err = time.Parse(time.DateOnly, *val)
			if err != nil {
				return false
			}
			if i == 1 && !q.Calendar {
				t = t.AddDate(0, 0, 1)
			}
		}
		bounds[i] = &t
	}
	a, b := bounds[0], bounds[1]
	if q.Calendar && (q.MeetingID != nil || a == nil || b == nil || b.Sub(*a) > 366*24*time.Hour) {
		return false
	}
	return a == nil || b == nil || b.After(*a)
}

type TeamMeetingItem struct {
	Details   map[string]any `json:"details,omitempty"`
	UpdatedAt string         `json:"updatedAt"`
	ID        string         `json:"id"`
	Title     string         `json:"title"`
	StartTime *time.Time     `json:"startTime"`
	EndTime   *time.Time     `json:"endTime"`
}
type TeamMeetingPage struct {
	Total    *int              `json:"total,omitempty"`
	Items    []TeamMeetingItem `json:"items"`
	NextPage *int              `json:"nextPage"`
}

func (r Reader) TeamMeetings(ctx context.Context, q TeamMeetingRequest) (TeamMeetingPage, error) {
	if !q.Valid() {
		return TeamMeetingPage{}, ErrInvalidRequest
	}
	query := `query RiidoCLITeamMeetings($workspace:String!,$team:String!,$query:String!,$meetingId:String,$from:String,$until:String,$page:Int!,$limit:Int!){getCLIMeetingList(workspaceId:$workspace,teamId:$team,query:$query,meetingId:$meetingId,from:$from,until:$until,page:$page,limit:$limit){items{id title updatedAt startTime endTime} nextPage}}`
	if q.Full || q.Calendar {
		query = `query RiidoCLITeamMeetings($workspace:String!,$team:String!,$query:String!,$meetingId:String,$from:String,$until:String,$page:Int!,$limit:Int!,$calendar:Boolean){
 getCLIMeetingList(withDetails:true,calendar:$calendar,workspaceId:$workspace,teamId:$team,query:$query,meetingId:$meetingId,from:$from,until:$until,page:$page,limit:$limit){
  items{id title updatedAt startTime endTime details{
   id title createdAt startTime endTime isAllDay meetingLocation meetingColor originalStartTime recurrence isInstance
   colorPalette{id colorHex colorHexLight}
   meetingAttendees{id memberOrder teamMember{` + meetingScopeMemberFields + `}}
   recurringMeeting{id}
  }}
  nextPage total
 }
}`
	}
	var data struct {
		Page *TeamMeetingPage `json:"getCLIMeetingList"`
	}
	if err := r.read(ctx, query, q, &data); err != nil {
		return TeamMeetingPage{}, err
	}
	if data.Page == nil || data.Page.Items == nil || len(data.Page.Items) > q.Limit || (data.Page.NextPage != nil && (*data.Page.NextPage != q.Page+1 || len(data.Page.Items) != q.Limit)) {
		return TeamMeetingPage{}, ErrInvalidResponse
	}
	if (q.Full || q.Calendar) && (data.Page.Total == nil || *data.Page.Total < 0) {
		return TeamMeetingPage{}, ErrInvalidResponse
	}
	seen := make(map[string]bool, len(data.Page.Items))
	for _, item := range data.Page.Items {
		if item.ID == "" || seen[item.ID] {
			return TeamMeetingPage{}, ErrInvalidResponse
		}
		if (q.Full || q.Calendar) && item.Details["id"] != item.ID {
			return TeamMeetingPage{}, ErrInvalidResponse
		}
		seen[item.ID] = true
	}
	return *data.Page, nil
}
