package userapi

import "context"

type BacklogItem struct {
	ID    string  `json:"id"`
	Title *string `json:"title"`
}

type BacklogPage struct {
	TeamID    string        `json:"teamId"`
	SectionID string        `json:"sectionId"`
	Page      int           `json:"page"`
	NextPage  *int          `json:"nextPage"`
	Items     []BacklogItem `json:"items"`
}

func (r Reader) BacklogList(ctx context.Context, team, section string, page ActivityPagination) (*BacklogPage, error) {
	if !teamWorkID.MatchString(team) || !teamWorkID.MatchString(section) || !ValidIntakePagination(page) {
		return nil, ErrInvalidRequest
	}
	pageNumber, pageLimit, _ := CommentPagination(page).valid()
	number, limit := int(pageNumber), int(pageLimit)
	const query = `query RiidoCLIBacklogList($team:String!,$section:String!,$page:Int!,$limit:Int!){getCLIBacklogList(teamId:$team,sectionId:$section,page:$page,limit:$limit){teamId sectionId page nextPage items{id title}}}`
	var data struct {
		Page *BacklogPage `json:"getCLIBacklogList"`
	}
	if err := r.read(ctx, query, map[string]any{"team": team, "section": section, "page": number, "limit": limit}, &data); err != nil {
		return nil, err
	}
	p := data.Page
	if p == nil || p.TeamID != team || p.SectionID != section || p.Page != number || p.Items == nil || len(p.Items) > limit || p.NextPage != nil && (*p.NextPage != number+1 || len(p.Items) != limit) {
		return nil, ErrInvalidResponse
	}
	seen := map[string]bool{}
	for _, item := range p.Items {
		if !teamWorkID.MatchString(item.ID) || seen[item.ID] {
			return nil, ErrInvalidResponse
		}
		seen[item.ID] = true
	}
	return p, nil
}
