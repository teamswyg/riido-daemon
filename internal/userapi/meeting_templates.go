package userapi

import "context"

type MeetingTemplatesRequest struct {
	WorkspaceID string `json:"workspace"`
	TeamID      string `json:"team"`
	Query       string `json:"query"`
	Page        int    `json:"page"`
	Limit       int    `json:"limit"`
}

func (q MeetingTemplatesRequest) Valid() bool {
	return ValidThreadReadID(q.WorkspaceID) && ValidThreadReadID(q.TeamID) && len(q.Query) <= 512 && q.Page >= 1 && q.Page <= 2147483647 && q.Limit >= 1 && q.Limit <= 100
}

type MeetingTemplate struct {
	ID             string  `json:"id"`
	Title          string  `json:"title"`
	UpdatedAt      string  `json:"updatedAt"`
	RepeatType     *string `json:"repeatType"`
	Timezone       *string `json:"timezone"`
	NextOccurrence *string `json:"nextOccurrence"`
}
type MeetingTemplatesPage struct {
	Items    []MeetingTemplate `json:"items"`
	NextPage *int              `json:"nextPage"`
}

func (r Reader) MeetingTemplates(ctx context.Context, q MeetingTemplatesRequest) (MeetingTemplatesPage, error) {
	if !q.Valid() {
		return MeetingTemplatesPage{}, ErrInvalidRequest
	}
	const query = `query RiidoCLIMeetingTemplates($workspace:String!,$team:String!,$query:String!,$page:Int!,$limit:Int!){getCLIMeetingTemplates(workspaceId:$workspace,teamId:$team,query:$query,page:$page,limit:$limit){items{id title updatedAt repeatType timezone nextOccurrence} nextPage}}`
	var data struct {
		Page *MeetingTemplatesPage `json:"getCLIMeetingTemplates"`
	}
	if err := r.read(ctx, query, q, &data); err != nil {
		return MeetingTemplatesPage{}, err
	}
	if data.Page == nil || data.Page.Items == nil || len(data.Page.Items) > q.Limit || (data.Page.NextPage != nil && (*data.Page.NextPage != q.Page+1 || len(data.Page.Items) != q.Limit)) {
		return MeetingTemplatesPage{}, ErrInvalidResponse
	}
	seen := make(map[string]bool, len(data.Page.Items))
	for _, item := range data.Page.Items {
		if !ValidThreadReadID(item.ID) || item.UpdatedAt == "" || seen[item.ID] {
			return MeetingTemplatesPage{}, ErrInvalidResponse
		}
		seen[item.ID] = true
	}
	return *data.Page, nil
}
