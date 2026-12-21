package userapi

import (
	"context"
	"encoding/json"
)

type BacklogItem struct {
	Details json.RawMessage `json:"details,omitempty"`
	ID      string          `json:"id"`
	Title   *string         `json:"title"`
}

type BacklogPage struct {
	Meta      json.RawMessage `json:"meta,omitempty"`
	TeamID    string          `json:"teamId"`
	SectionID string          `json:"sectionId"`
	Page      int             `json:"page"`
	NextPage  *int            `json:"nextPage"`
	Items     []BacklogItem   `json:"items"`
}

func (r Reader) BacklogList(ctx context.Context, team, section string, page ActivityPagination) (*BacklogPage, error) {
	if !teamWorkID.MatchString(team) || !teamWorkID.MatchString(section) || !ValidIntakePagination(page) {
		return nil, ErrInvalidRequest
	}
	number, limit, _ := CommentPagination(page).nativeRange()
	if limit > nativeOffsetLimit {
		rows, meta, err := collectOffsetPages(ctx, CommentPagination(page), func(q CommentPagination) ([]BacklogItem, *OffsetMeta, error) {
			result, err := r.backlogPage(ctx, team, section, ActivityPagination(q))
			if err != nil {
				return nil, nil, err
			}
			var m OffsetMeta
			if json.Unmarshal(result.Meta, &m) != nil {
				return nil, nil, ErrInvalidResponse
			}
			return result.Items, &m, nil
		}, func(i BacklogItem) string { return i.ID })
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(meta)
		if err != nil {
			return nil, err
		}
		result := &BacklogPage{TeamID: team, SectionID: section, Page: int(number), Items: rows, Meta: raw}
		if *meta.CurrentPage < *meta.LastPage {
			next := int(number + 1)
			result.NextPage = &next
		}
		return result, nil
	}
	return r.backlogPage(ctx, team, section, page)
}

func (r Reader) backlogPage(ctx context.Context, team, section string, page ActivityPagination) (*BacklogPage, error) {
	pageNumber, pageLimit, _ := CommentPagination(page).valid()
	number, limit := int(pageNumber), int(pageLimit)
	const query = `query RiidoCLIBacklogList($team:String!,$section:String!,$page:Int!,$limit:Int!){getCLIBacklogList(teamId:$team,sectionId:$section,page:$page,limit:$limit){teamId sectionId page nextPage meta items{id title details}}}`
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
