package userapi

import "context"

type DocumentHistoryRequest struct {
	Team      string `json:"team"`
	Workspace string `json:"workspace"`
	Document  string `json:"document"`
	Page      int    `json:"page"`
	Limit     int    `json:"limit"`
	Version   string `json:"version,omitempty"`
}

func (q DocumentHistoryRequest) Valid() bool {
	return ValidThreadReadID(q.Team) && ValidThreadReadID(q.Workspace) && ValidThreadReadID(q.Document) && q.Page >= 1 && q.Page <= 2147483647 && q.Limit >= 1 && q.Limit <= 100 && (q.Version == "" || ValidThreadReadID(q.Version) && q.Page == 1 && q.Limit == 1)
}

type DocumentVersion struct {
	ID            string  `json:"id"`
	VersionNumber int     `json:"versionNumber"`
	CreatedAt     string  `json:"createdAt"`
	HTML          *string `json:"html,omitempty"`
}
type DocumentHistoryPage struct {
	ResourceID string            `json:"resourceId,omitempty"`
	Items      []DocumentVersion `json:"items"`
	NextPage   *int              `json:"nextPage"`
}

func (r Reader) DocumentHistory(ctx context.Context, q DocumentHistoryRequest) (DocumentHistoryPage, error) {
	if !q.Valid() {
		return DocumentHistoryPage{}, ErrInvalidRequest
	}
	const query = `query RiidoCLIDocumentHistory($workspace:String!,$team:String!,$document:String!,$page:Int!,$limit:Int!,$version:String){getCLIDocumentHistory(workspaceId:$workspace,teamId:$team,documentId:$document,page:$page,limit:$limit,versionId:$version){resourceId items{id versionNumber createdAt html} nextPage}}`
	var data struct {
		Page *DocumentHistoryPage `json:"getCLIDocumentHistory"`
	}
	if err := r.read(ctx, query, q, &data); err != nil {
		return DocumentHistoryPage{}, err
	}
	p := data.Page
	if p == nil || p.Items == nil || len(p.Items) > q.Limit || p.NextPage != nil && (*p.NextPage != q.Page+1 || len(p.Items) != q.Limit) || q.Version != "" && (len(p.Items) != 1 || p.NextPage != nil) {
		return DocumentHistoryPage{}, ErrInvalidResponse
	}
	seen := map[string]bool{}
	for _, v := range p.Items {
		if seen[v.ID] || !ValidThreadReadID(v.ID) || v.CreatedAt == "" || v.VersionNumber < 0 || (q.Version == "" && v.HTML != nil) || (q.Version != "" && (q.Version != v.ID || v.HTML == nil)) {
			return DocumentHistoryPage{}, ErrInvalidResponse
		}
		seen[v.ID] = true
	}
	return *p, nil
}
