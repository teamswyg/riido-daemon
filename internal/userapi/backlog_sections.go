package userapi

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"
)

type BacklogSection struct {
	ID        string `json:"id"`
	Name      string `json:"sectionName"`
	Order     int    `json:"sectionOrder"`
	Status    string `json:"status"`
	UpdatedAt string `json:"updatedAt"`
}

func (r Reader) BacklogSections(ctx context.Context, team string) ([]BacklogSection, error) {
	if !teamWorkID.MatchString(team) {
		return nil, ErrInvalidRequest
	}
	const query = `query RiidoCLIBacklogSections($team:String!){getBacklogSections(teamId:$team,getBacklogSectionsDto:{flat:"true"})}`
	var data struct {
		Sections []BacklogSection `json:"getBacklogSections"`
	}
	if err := r.read(ctx, query, map[string]string{"team": team}, &data); err != nil {
		return nil, err
	}
	if data.Sections == nil {
		return nil, ErrInvalidResponse
	}
	seen := map[string]bool{}
	active := make([]BacklogSection, 0, len(data.Sections))
	for _, s := range data.Sections {
		if _, err := time.Parse(time.RFC3339Nano, s.UpdatedAt); err != nil || !teamWorkID.MatchString(s.ID) || seen[s.ID] || s.Status == "" {
			return nil, ErrInvalidResponse
		}
		seen[s.ID] = true
		if s.Status == "active" {
			active = append(active, s)
		}
	}
	slices.SortStableFunc(active, func(a, b BacklogSection) int { return cmp.Compare(a.Order, b.Order) })
	return active, nil
}

type SectionFilter struct {
	Flat        bool     `json:"-"`
	Page        int      `json:"page,string"`
	Limit       int      `json:"limit,string"`
	Query       string   `json:"query,omitempty"`
	MemberIDs   []string `json:"memberIds,omitempty"`
	LabelIDs    []string `json:"labelIds,omitempty"`
	Urgents     []string `json:"urgents,omitempty"`
	Importances []int    `json:"importances,omitempty"`
	Conversed   string   `json:"conversed,omitempty"`
}

func (r Reader) SectionPage(ctx context.Context, team string, o SectionFilter) (json.RawMessage, error) {
	if !teamWorkID.MatchString(team) || o.Limit < 1 || o.Limit > 100 || o.Page < 1 || o.Page > 2147483647/o.Limit {
		return nil, ErrInvalidRequest
	}
	var dto any = o
	if o.Flat {
		dto = map[string]string{"flat": "true"}
	}
	var data struct {
		Value json.RawMessage `json:"getBacklogSections"`
	}
	err := r.read(ctx, `query CLISectionPage($team:String!,$options:JSON!){getBacklogSections(teamId:$team,getBacklogSectionsDto:$options)}`, map[string]any{"team": team, "options": dto}, &data)
	if err != nil {
		return nil, err
	}
	if len(data.Value) == 0 || o.Flat && data.Value[0] != '[' || !o.Flat && data.Value[0] != '{' {
		return nil, ErrInvalidResponse
	}
	if !o.Flat {
		return data.Value, nil
	}
	var items []BacklogSection
	if json.Unmarshal(data.Value, &items) != nil {
		return nil, ErrInvalidResponse
	}
	start := min((o.Page-1)*o.Limit, len(items))
	return json.Marshal(map[string]any{"sections": items[start:min(start+o.Limit, len(items))], "page": o.Page, "total": len(items)})
}
