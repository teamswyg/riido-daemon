package userapi

import (
	"context"
	"encoding/json"
	"time"
)

const sprintFields = "id sprintNumber title description startDate endDate createdAt"

type SprintNote struct {
	ID       string `json:"id"`
	Order    int    `json:"releaseNoteOrder"`
	Empty    bool   `json:"isEmpty"`
	Document struct {
		ID     *string `json:"id"`
		Tiptap *string `json:"tiptapDocumentId"`
	} `json:"document"`
}
type Sprint struct {
	CreatedAt   string        `json:"createdAt,omitempty"`
	Current     *bool         `json:"isCurrentSprint,omitempty"`
	Notes       *[]SprintNote `json:"releaseNotes,omitempty"`
	ID          string        `json:"id"`
	Number      int           `json:"sprintNumber"`
	Title       string        `json:"title"`
	Description string        `json:"description"`
	StartDate   string        `json:"startDate"`
	EndDate     string        `json:"endDate"`
	State       string        `json:"state,omitempty"`
	Tasks       *int          `json:"tasksCount,omitempty"`
	Projects    *int          `json:"projectsCount,omitempty"`
	Completed   *int          `json:"completedTasksCount,omitempty"`
}

func (s Sprint) valid() bool {
	start, e1 := time.Parse(time.RFC3339Nano, s.StartDate)
	end, e2 := time.Parse(time.RFC3339Nano, s.EndDate)
	return teamWorkID.MatchString(s.ID) && e1 == nil && e2 == nil && !end.Before(start)
}

type SprintPage struct {
	Count   int         `json:"count"`
	Sprints []Sprint    `json:"sprints"`
	Meta    *OffsetMeta `json:"meta"`
}

func ValidSprintPagination(page ActivityPagination) bool {
	n, l, ok := CommentPagination(page).nativeRange()
	return ok && n*l <= 2147483647
}

func (r Reader) SprintList(ctx context.Context, team string, page ActivityPagination) (*SprintPage, error) {
	if !teamWorkID.MatchString(team) || !ValidSprintPagination(page) {
		return nil, ErrInvalidRequest
	}
	_, limit, _ := CommentPagination(page).nativeRange()
	if limit > nativeOffsetLimit {
		rows, meta, err := collectOffsetPages(ctx, CommentPagination(page), func(q CommentPagination) ([]Sprint, *OffsetMeta, error) {
			result, err := r.sprintPage(ctx, team, ActivityPagination(q))
			if err != nil {
				return nil, nil, err
			}
			return result.Sprints, result.Meta, nil
		}, func(s Sprint) string { return s.ID })
		if err != nil {
			return nil, err
		}
		return &SprintPage{Sprints: rows, Meta: meta}, nil
	}
	return r.sprintPage(ctx, team, page)
}

func (r Reader) sprintPage(ctx context.Context, team string, page ActivityPagination) (*SprintPage, error) {
	const query = "query RiidoCLISprints($team:String!,$options:SprintP01OffsetInput!){getSprints(teamId:$team,offsetBasedPaginationDto:$options){sprints{" + sprintFields + " isCurrentSprint state tasksCount projectsCount completedTasksCount} meta{total currentPage nextPage prevPage lastPage}}}"
	var data struct {
		Page *SprintPage `json:"getSprints"`
	}
	if err := r.read(ctx, query, map[string]any{"team": team, "options": map[string]string{"page": page.Page, "limit": page.Limit}}, &data); err != nil {
		return nil, err
	}
	p := data.Page
	if p == nil || p.Sprints == nil || !validCommentMeta(p.Meta, CommentPagination(page)) {
		return nil, ErrInvalidResponse
	}
	number, limit, _ := CommentPagination(page).nativeRange()
	if int64(len(p.Sprints)) != min(limit, max(int64(*p.Meta.Total)-(number-1)*limit, 0)) {
		return nil, ErrInvalidResponse
	}
	seen := map[string]bool{}
	for _, s := range p.Sprints {
		if !s.valid() || seen[s.ID] {
			return nil, ErrInvalidResponse
		}
		seen[s.ID] = true
	}
	return p, nil
}

// An empty sprint ID requests the team's current sprint, which may be absent.
func (r Reader) SprintGet(ctx context.Context, team, id string) (*Sprint, error) {
	if !teamWorkID.MatchString(team) || id != "" && !teamWorkID.MatchString(id) {
		return nil, ErrInvalidRequest
	}
	vars := map[string]string{"team": team}
	query := "query RiidoCLICurrentSprint($team:String!){item:getCurrentSprint(teamId:$team){" + sprintFields + "}}"
	if id != "" {
		vars["id"] = id
		query = "query RiidoCLISprint($team:String!,$id:String!){item:getSprint(teamId:$team,sprintId:$id){" + sprintFields + " releaseNotes{id releaseNoteOrder isEmpty document{id tiptapDocumentId}} tasksCount projectsCount completedTasksCount}}"
	}
	var data struct {
		Item json.RawMessage `json:"item"`
	}
	if err := r.read(ctx, query, vars, &data); err != nil {
		return nil, err
	}
	if string(data.Item) == "null" && id == "" {
		return nil, nil
	}
	var s Sprint
	if json.Unmarshal(data.Item, &s) != nil || !s.valid() || id != "" && s.ID != id {
		return nil, ErrInvalidResponse
	}
	// Current only contains the identity and dates. Read counts from the same
	// sprint under the same read session, never infer zero from omitted fields.
	if id == "" && (s.Tasks == nil || s.Completed == nil) {
		detail, err := r.SprintGet(ctx, team, s.ID)
		if err != nil {
			return nil, err
		}
		current := true
		detail.Current = &current
		return detail, nil
	}
	return &s, nil
}

type SprintPreview struct {
	Scheduled bool    `json:"scheduled"`
	StartDate *string `json:"startDate"`
	EndDate   *string `json:"endDate"`
}

func (r Reader) PreviewSprint(ctx context.Context, workspace, team string) (*SprintPreview, error) {
	const query = "query RiidoCLIPreviewSprint($workspaceId:String!,$teamId:String!){previewCLISprint(workspaceId:$workspaceId,teamId:$teamId){scheduled startDate endDate}}"
	var data struct {
		Preview *SprintPreview `json:"previewCLISprint"`
	}
	if err := r.read(ctx, query, map[string]string{"workspaceId": workspace, "teamId": team}, &data); err != nil {
		return nil, err
	}
	v := data.Preview
	if v == nil {
		return nil, ErrInvalidResponse
	}
	if v.Scheduled {
		if v.StartDate == nil || v.EndDate == nil {
			return nil, ErrInvalidResponse
		}
		start, e1 := time.Parse(time.RFC3339, *v.StartDate)
		end, e2 := time.Parse(time.RFC3339, *v.EndDate)
		if e1 != nil || e2 != nil || !end.After(start) {
			return nil, ErrInvalidResponse
		}
	}
	return v, nil
}
