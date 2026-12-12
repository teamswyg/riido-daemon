package userapi

import (
	"cmp"
	"context"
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
