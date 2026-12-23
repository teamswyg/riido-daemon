package userapi

import (
	"context"
	"math"
	"strconv"
)

const intakeListQuery = `query RiidoCLIIntakeList($team:String!,$options:IntakeP03GetIntakesInput!){
 getIntakes(teamId:$team,getIntakesDto:$options){intakes{id title status createdAt closedAt urgent createdBy{id status workspaceProfile{nickname status avatar{fileLocation}}} intakeLabels{id labelOrder label{id labelName labelColor colorPalette{id colorHex colorHexLight}}}} meta{total currentPage lastPage nextPage prevPage}}
}`

const intakeGetQuery = `query RiidoCLIIntakeGet($team:String!,$id:String!,$body:Boolean!){
 getIntake(teamId:$team,intakeId:$id){id title status createdAt updatedAt urgent importance startDate closedDate deletedAt isPermaDeleted notificationSubscribed lastUpdatedBy{id status workspaceProfile{nickname status avatar{fileLocation}}} intakeLabels{id labelOrder label{id labelName labelColor colorPalette{id colorHex colorHexLight}}} endDate estimate intakeReviewId reviewSnapshotAvailable createdBy{id status workspaceProfile{nickname status avatar{fileLocation}}} assignee{id status workspaceProfile{nickname status avatar{fileLocation}}} document @include(if:$body){id content tiptapDocumentId}}
}`

type IntakeMember struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Profile *struct {
		Nickname string `json:"nickname"`
		Status   string `json:"status"`
		Avatar   *struct {
			Location string `json:"fileLocation"`
		} `json:"avatar"`
	} `json:"workspaceProfile"`
}
type IntakeSummary struct {
	ClosedAt     *string       `json:"closedAt,omitempty"`
	CreatedBy    *IntakeMember `json:"createdBy,omitempty"`
	Urgent       *string       `json:"urgent"`
	IntakeLabels []WorkLabel   `json:"intakeLabels"`
	ID           string        `json:"id"`
	Title        string        `json:"title"`
	Status       string        `json:"status"`
	CreatedAt    string        `json:"createdAt"`
}

type IntakeDocument struct {
	TiptapDocumentID *string `json:"tiptapDocumentId,omitempty"`
	ID               string  `json:"id"`
	Content          *string `json:"content"`
}

type IntakeDetail struct {
	LastUpdatedBy           *IntakeMember   `json:"lastUpdatedBy,omitempty"`
	StartDate               *string         `json:"startDate"`
	ClosedDate              *string         `json:"closedDate"`
	DeletedAt               *string         `json:"deletedAt"`
	IsPermaDeleted          *bool           `json:"isPermaDeleted,omitempty"`
	NotificationSubscribed  *bool           `json:"notificationSubscribed,omitempty"`
	Importance              *int            `json:"importance"`
	IntakeReviewID          *string         `json:"intakeReviewId,omitempty"`
	ReviewSnapshotAvailable bool            `json:"reviewSnapshotAvailable"`
	Assignee                *IntakeMember   `json:"assignee,omitempty"`
	Document                *IntakeDocument `json:"document,omitempty"`
	IntakeSummary
	UpdatedAt string `json:"updatedAt"`

	EndDate  *string `json:"endDate"`
	Estimate *int    `json:"estimate"`
}

type IntakePage struct {
	Count   int             `json:"count"`
	Intakes []IntakeSummary `json:"intakes"`
	Meta    *OffsetMeta     `json:"meta"`
}

// The server computes both the offset and the end of the page as PostgreSQL integers.
func ValidIntakePagination(page ActivityPagination) bool {
	number, limit, valid := CommentPagination(page).nativeRange()
	return valid && page.Page == strconv.FormatInt(number, 10) && page.Limit == strconv.FormatInt(limit, 10) && number*limit <= math.MaxInt32
}

type IntakeFilters struct {
	Start, End                                string
	Order                                     string
	Urgents, Statuses, LabelIDs, CreatedByIDs []string
}

func (r Reader) IntakeList(ctx context.Context, team string, page ActivityPagination, closed bool, filters IntakeFilters) (*IntakePage, error) {
	if !teamWorkID.MatchString(team) || !ValidIntakePagination(page) {
		return nil, ErrInvalidRequest
	}
	_, limit, _ := CommentPagination(page).nativeRange()
	if limit > nativeOffsetLimit {
		rows, meta, err := collectOffsetPages(ctx, CommentPagination(page), func(q CommentPagination) ([]IntakeSummary, *OffsetMeta, error) {
			result, err := r.intakePage(ctx, team, ActivityPagination(q), closed, filters)
			if err != nil {
				return nil, nil, err
			}
			return result.Intakes, result.Meta, nil
		}, func(i IntakeSummary) string { return i.ID })
		if err != nil {
			return nil, err
		}
		return &IntakePage{Intakes: rows, Meta: meta}, nil
	}
	return r.intakePage(ctx, team, page, closed, filters)
}

func (r Reader) intakePage(ctx context.Context, team string, page ActivityPagination, closed bool, filters IntakeFilters) (*IntakePage, error) {
	number, limit, _ := CommentPagination(page).valid()
	options := map[string]any{"page": page.Page, "limit": page.Limit, "closed": strconv.FormatBool(closed)}
	if filters.Start != "" {
		options["createdAtStart"] = filters.Start
	}
	if filters.End != "" {
		options["createdAtEnd"] = filters.End
	}
	if filters.Order != "" {
		options["orderByOption"] = filters.Order
	}
	for key, values := range map[string][]string{"urgents": filters.Urgents, "statuses": filters.Statuses, "labelIds": filters.LabelIDs, "createdByIds": filters.CreatedByIDs} {
		if len(values) > 0 {
			options[key] = values
		}
	}
	vars := map[string]any{"team": team, "options": options}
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

func (r Reader) IntakeGet(ctx context.Context, team, id string, body bool) (*IntakeDetail, error) {
	if !teamWorkID.MatchString(team) || !teamWorkID.MatchString(id) {
		return nil, ErrInvalidRequest
	}
	var data struct {
		Item *IntakeDetail `json:"getIntake"`
	}
	if err := r.read(ctx, intakeGetQuery, map[string]any{"team": team, "id": id, "body": body}, &data); err != nil {
		return nil, err
	}
	if data.Item == nil || data.Item.ID != id || data.Item.Status == "" || data.Item.CreatedAt == "" || data.Item.UpdatedAt == "" {
		return nil, ErrInvalidResponse
	}
	doc := data.Item.Document
	if doc == nil {
		return data.Item, nil
	}
	if !body || !teamWorkID.MatchString(doc.ID) {
		return nil, ErrInvalidResponse
	}
	// The intake row can retain the creation text after a browser edit.
	// Closed requests intentionally expose the snapshot taken at review.
	if data.Item.Status == "open" {
		live, err := r.DocumentBody(ctx, team, "intake", id)
		if err != nil {
			return nil, err
		}
		if live.DocumentID != doc.ID {
			return nil, ErrConflict
		}
		doc.Content = live.Content
	} else if doc.Content == nil {
		return nil, ErrInvalidResponse
	}
	return data.Item, nil
}
