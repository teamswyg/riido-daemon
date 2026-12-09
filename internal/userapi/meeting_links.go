package userapi

import "context"

type MeetingLinksRequest struct {
	WorkspaceID string `json:"workspace"`
	TeamID      string `json:"team"`
	MeetingID   string `json:"meeting"`
	Page        int    `json:"page"`
	Limit       int    `json:"limit"`
}

func (q MeetingLinksRequest) Valid() bool {
	return ValidThreadReadID(q.WorkspaceID) && ValidThreadReadID(q.TeamID) && ValidThreadReadID(q.MeetingID) && q.Page >= 1 && q.Page <= 2147483647 && q.Limit >= 1 && q.Limit <= 100
}

type MeetingLink struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	Name        string `json:"name"`
	Description string `json:"description"`
}
type MeetingLinksPage struct {
	Items    []MeetingLink `json:"items"`
	NextPage *int          `json:"nextPage"`
}

func (r Reader) MeetingLinks(ctx context.Context, q MeetingLinksRequest) (MeetingLinksPage, error) {
	if !q.Valid() {
		return MeetingLinksPage{}, ErrInvalidRequest
	}
	const query = `query RiidoCLIMeetingLinks($workspace:String!,$team:String!,$meeting:String!,$page:Int!,$limit:Int!){getCLIMeetingLinks(workspaceId:$workspace,teamId:$team,meetingId:$meeting,page:$page,limit:$limit){items{id name url description} nextPage}}`
	var data struct {
		Page *MeetingLinksPage `json:"getCLIMeetingLinks"`
	}
	if err := r.read(ctx, query, q, &data); err != nil {
		return MeetingLinksPage{}, err
	}
	if data.Page == nil || data.Page.Items == nil || len(data.Page.Items) > q.Limit || (data.Page.NextPage != nil && (*data.Page.NextPage != q.Page+1 || len(data.Page.Items) != q.Limit)) {
		return MeetingLinksPage{}, ErrInvalidResponse
	}
	seen := make(map[string]bool, len(data.Page.Items))
	for _, item := range data.Page.Items {
		if !ValidThreadReadID(item.ID) || seen[item.ID] {
			return MeetingLinksPage{}, ErrInvalidResponse
		}
		seen[item.ID] = true
	}
	return *data.Page, nil
}
