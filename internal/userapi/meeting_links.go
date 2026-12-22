package userapi

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"strings"
)

type MeetingPageRequest struct {
	WorkspaceID string `json:"workspace"`
	TeamID      string `json:"team"`
	MeetingID   string `json:"meeting"`
	Page        int    `json:"page"`
	Limit       int    `json:"limit"`
}

func (q MeetingPageRequest) Valid() bool {
	return ValidThreadReadID(q.WorkspaceID) && ValidThreadReadID(q.TeamID) && ValidThreadReadID(q.MeetingID) && q.Page >= 1 && q.Page <= 2147483647 && q.Limit >= 1 && q.Limit <= 100
}

type MeetingLinksRequest = MeetingPageRequest

type MeetingLink struct {
	CreatedAt        string `json:"createdAt"`
	IsLogoCustomized bool   `json:"isLogoCustomized"`
	Logo             *struct {
		FileLocation string `json:"fileLocation"`
	} `json:"logo"`
	ID          string `json:"id"`
	URL         string `json:"url"`
	Name        string `json:"name"`
	Description string `json:"description"`
}
type MeetingLinksPage struct {
	Description      *string         `json:"description,omitempty"`
	DocumentID       *string         `json:"documentId,omitempty"`
	TiptapDocumentID *string         `json:"tiptapDocumentId,omitempty"`
	Linked           json.RawMessage `json:"linkedComponents,omitempty"`
	Online           *bool           `json:"isOnline,omitempty"`
	Items            []MeetingLink   `json:"items"`
	NextPage         *int            `json:"nextPage"`
}

func (r Reader) MeetingLinks(ctx context.Context, q MeetingLinksRequest, detail ...bool) (MeetingLinksPage, error) {
	if !q.Valid() {
		return MeetingLinksPage{}, ErrInvalidRequest
	}
	query := `query RiidoCLIMeetingLinks($workspace:String!,$team:String!,$meeting:String!,$page:Int!,$limit:Int!){getCLIMeetingLinks(workspaceId:$workspace,teamId:$team,meetingId:$meeting,page:$page,limit:$limit){items{id name url description isLogoCustomized createdAt logo{fileLocation}} nextPage}}`
	if len(detail) > 0 && detail[0] {
		query = strings.Replace(query, "getCLIMeetingLinks(workspaceId:", "getCLIMeetingLinks(withDetails:true,workspaceId:", 1)
		query = strings.Replace(query, "{items{id", "{linkedComponents isOnline description documentId tiptapDocumentId items{id", 1)
	}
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

type MeetingCard struct {
	MemberID  *string `json:"memberId,omitempty"`
	ID        string  `json:"id"`
	GroupID   string  `json:"groupId"`
	Preview   string  `json:"preview"`
	Revision  string  `json:"revision"`
	Converted bool    `json:"converted"`
}
type MeetingCardsPage struct {
	Items    []MeetingCard `json:"items"`
	NextPage *int          `json:"nextPage"`
}

func (r Reader) MeetingCards(ctx context.Context, q MeetingPageRequest) (MeetingCardsPage, error) {
	if !q.Valid() {
		return MeetingCardsPage{}, ErrInvalidRequest
	}
	const query = `query RiidoCLIMeetingCards($workspace:String!,$team:String!,$meeting:String!,$page:Int!,$limit:Int!){getCLIMeetingCards(workspaceId:$workspace,teamId:$team,meetingId:$meeting,page:$page,limit:$limit){items{id groupId memberId preview revision converted} nextPage}}`
	var data struct {
		Page *MeetingCardsPage `json:"getCLIMeetingCards"`
	}
	if err := r.read(ctx, query, q, &data); err != nil {
		return MeetingCardsPage{}, err
	}
	if data.Page == nil || data.Page.Items == nil || len(data.Page.Items) > q.Limit || (data.Page.NextPage != nil && (*data.Page.NextPage != q.Page+1 || len(data.Page.Items) != q.Limit)) {
		return MeetingCardsPage{}, ErrInvalidResponse
	}
	seen := make(map[string]bool, len(data.Page.Items))
	for _, card := range data.Page.Items {
		_, err := hex.DecodeString(card.Revision)
		if !ValidThreadReadID(card.ID) || !ValidThreadReadID(card.GroupID) || seen[card.ID] || len(card.Revision) != 64 || strings.ToLower(card.Revision) != card.Revision || err != nil {
			return MeetingCardsPage{}, ErrInvalidResponse
		}
		seen[card.ID] = true
	}
	return *data.Page, nil
}
