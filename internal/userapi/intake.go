package userapi

import (
	"context"
	"math"
	"strconv"
)

const intakeListQuery = `query RiidoCLIIntakeList($team:String!,$options:IntakeP03GetIntakesInput!){
 getIntakes(teamId:$team,getIntakesDto:$options){intakes{id title status createdAt} meta{total currentPage lastPage nextPage prevPage}}
}`

const intakeGetQuery = `query RiidoCLIIntakeGet($team:String!,$id:String!){
 getIntake(teamId:$team,intakeId:$id){id title status createdAt updatedAt urgent endDate estimate}
}`

type IntakeSummary struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
}

type IntakeDetail struct {
	IntakeSummary
	UpdatedAt string  `json:"updatedAt"`
	Urgent    *string `json:"urgent"`
	EndDate   *string `json:"endDate"`
	Estimate  *int    `json:"estimate"`
}

type IntakePage struct {
	Intakes []IntakeSummary `json:"intakes"`
	Meta    *OffsetMeta     `json:"meta"`
}

// The server computes both the offset and the end of the page as PostgreSQL integers.
func ValidIntakePagination(page ActivityPagination) bool {
	number, limit, _ := CommentPagination(page).valid()
	return page.Valid() && number*limit <= math.MaxInt32
}

func (r Reader) IntakeList(ctx context.Context, team string, page ActivityPagination, closed bool) (*IntakePage, error) {
	if !teamWorkID.MatchString(team) || !ValidIntakePagination(page) {
		return nil, ErrInvalidRequest
	}
	number, limit, _ := CommentPagination(page).valid()
	vars := map[string]any{"team": team, "options": map[string]string{"page": page.Page, "limit": page.Limit, "closed": strconv.FormatBool(closed)}}
	var data struct {
		Page *IntakePage `json:"getIntakes"`
	}
	if err := r.read(ctx, intakeListQuery, vars, &data); err != nil {
		return nil, err
	}
	p := data.Page
	if p == nil || p.Intakes == nil || !validCommentMeta(p.Meta, CommentPagination(page)) {
		return nil, ErrInvalidResponse
	}
	remaining := max(int64(*p.Meta.Total)-(number-1)*limit, 0)
	if int64(len(p.Intakes)) != min(limit, remaining) {
		return nil, ErrInvalidResponse
	}
	seen := make(map[string]bool, len(p.Intakes))
	for _, item := range p.Intakes {
		if !teamWorkID.MatchString(item.ID) || seen[item.ID] || item.Status == "" || item.CreatedAt == "" {
			return nil, ErrInvalidResponse
		}
		seen[item.ID] = true
	}
	return p, nil
}

func (r Reader) IntakeGet(ctx context.Context, team, id string) (*IntakeDetail, error) {
	if !teamWorkID.MatchString(team) || !teamWorkID.MatchString(id) {
		return nil, ErrInvalidRequest
	}
	var data struct {
		Item *IntakeDetail `json:"getIntake"`
	}
	if err := r.read(ctx, intakeGetQuery, map[string]string{"team": team, "id": id}, &data); err != nil {
		return nil, err
	}
	if data.Item == nil || data.Item.ID != id || data.Item.Status == "" || data.Item.CreatedAt == "" || data.Item.UpdatedAt == "" {
		return nil, ErrInvalidResponse
	}
	return data.Item, nil
}
