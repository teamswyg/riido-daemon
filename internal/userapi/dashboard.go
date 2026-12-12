package userapi

import (
	"context"
	"math"
	"time"
)

type DashboardRequest struct {
	WorkspaceID string `json:"workspace"`
	TeamID      string `json:"team"`
	From        string `json:"from"`
	Through     string `json:"through"`
	Page        int    `json:"page"`
	Limit       int    `json:"limit"`
}

func (q DashboardRequest) Valid() bool {
	start, e1 := time.Parse(time.DateOnly, q.From)
	end, e2 := time.Parse(time.DateOnly, q.Through)
	return ValidThreadReadID(q.WorkspaceID) && ValidThreadReadID(q.TeamID) &&
		e1 == nil && e2 == nil && !start.IsZero() && !end.Before(start) && end.Year() < 9999 &&
		q.Page > 0 && q.Page <= math.MaxInt32 && q.Limit > 0 && q.Limit <= 100 && q.Page-1 <= math.MaxInt32/q.Limit
}

type Dashboard struct {
	WorkspaceID string         `json:"workspaceId"`
	TeamID      string         `json:"teamId"`
	From        string         `json:"from"`
	Through     string         `json:"through"`
	Timezone    string         `json:"timezone"`
	NotStarted  int            `json:"notStarted"`
	InProgress  int            `json:"inProgress"`
	Completed   int            `json:"completed"`
	DueSoon     int            `json:"dueSoon"`
	Overdue     int            `json:"overdue"`
	Backlogs    int            `json:"backlogs"`
	Intakes     int            `json:"intakes"`
	Page        int            `json:"page"`
	NextPage    *int           `json:"nextPage"`
	Tasks       []DashboardRow `json:"tasks"`
}

type DashboardRow struct {
	ID        string `json:"id"`
	KeyNumber string `json:"keyNumber"`
	Title     string `json:"title"`
	Status    string `json:"status"`
}

func (r Reader) Dashboard(ctx context.Context, q DashboardRequest) (*Dashboard, error) {
	if !q.Valid() {
		return nil, ErrInvalidRequest
	}
	const op = `query CLIDashboard($workspace:String!,$team:String!,$from:String!,$through:String!,$page:Int!,$limit:Int!){
        getCLIDashboard(workspaceId:$workspace,teamId:$team,from:$from,through:$through,page:$page,limit:$limit){
            workspaceId teamId from through timezone notStarted inProgress completed dueSoon overdue backlogs intakes
            page nextPage tasks{id keyNumber title status}
        }
    }`
	var data struct {
		Report *Dashboard `json:"getCLIDashboard"`
	}
	if err := r.read(ctx, op, q, &data); err != nil {
		return nil, err
	}
	v := data.Report
	if v == nil || v.WorkspaceID != q.WorkspaceID || v.TeamID != q.TeamID || v.From != q.From || v.Through != q.Through || v.Timezone != "UTC" || v.Page != q.Page || v.Tasks == nil {
		return nil, ErrInvalidResponse
	}
	if min(v.NotStarted, v.InProgress, v.Completed, v.DueSoon, v.Overdue, v.Backlogs, v.Intakes) < 0 {
		return nil, ErrInvalidResponse
	}
	remaining := v.NotStarted + v.InProgress + v.Completed - (q.Page-1)*q.Limit
	if len(v.Tasks) != min(max(remaining, 0), q.Limit) || (remaining > q.Limit) != (v.NextPage != nil) || v.NextPage != nil && *v.NextPage != q.Page+1 {
		return nil, ErrInvalidResponse
	}
	seen := make(map[string]bool, len(v.Tasks))
	for _, row := range v.Tasks {
		if !ValidThreadReadID(row.ID) || seen[row.ID] {
			return nil, ErrInvalidResponse
		}
		switch row.Status {
		case "notStarted", "inProgress", "completed":
			seen[row.ID] = true
		default:
			return nil, ErrInvalidResponse
		}
	}
	return v, nil
}
