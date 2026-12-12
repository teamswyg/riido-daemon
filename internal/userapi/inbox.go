package userapi

import (
	"context"
	"strings"
)

type InboxRequest struct {
	Workspace string `json:"workspace"`
	Page      int    `json:"page"`
	Limit     int    `json:"limit"`
	Mentions  bool   `json:"mentions"`
	Unread    bool   `json:"unread"`
}
type InboxItem struct {
	ID        string  `json:"id"`
	Category  string  `json:"category"`
	Event     string  `json:"event"`
	CreatedAt string  `json:"createdAt"`
	IsRead    bool    `json:"isRead"`
	WorkTitle *string `json:"workTitle,omitempty"`
	WorkPath  *string `json:"workPath,omitempty"`
}
type InboxPage struct {
	Items    []InboxItem `json:"items"`
	NextPage *int        `json:"nextPage,omitempty"`
}

func (q InboxRequest) Valid() bool {
	return ValidThreadReadID(q.Workspace) && q.Page >= 1 && q.Page <= 1000000 && q.Limit >= 1 && q.Limit <= 100
}

func (r Reader) Inbox(ctx context.Context, q InboxRequest) (InboxPage, error) {
	if !q.Valid() {
		return InboxPage{}, ErrInvalidRequest
	}
	var out struct {
		Page *InboxPage `json:"getCLIInbox"`
	}
	const op = "query CLIInbox($workspace:String!,$page:Int!,$limit:Int!,$mentions:Boolean!,$unread:Boolean!){getCLIInbox(workspaceId:$workspace,page:$page,limit:$limit,mentions:$mentions,unread:$unread){items{id category event createdAt isRead workTitle workPath} nextPage}}"
	if err := r.read(ctx, op, q, &out); err != nil {
		return InboxPage{}, err
	}
	p := out.Page
	if p == nil || p.Items == nil || len(p.Items) > q.Limit || p.NextPage != nil && (*p.NextPage != q.Page+1 || len(p.Items) != q.Limit) {
		return InboxPage{}, ErrInvalidResponse
	}
	seen := map[string]bool{}
	for _, n := range p.Items {
		if !ValidThreadReadID(n.ID) || seen[n.ID] || n.Category == "" || n.Event == "" || n.CreatedAt == "" || q.Unread && n.IsRead || q.Mentions && (n.Event != "mention" && n.Event != "mentioned") {
			return InboxPage{}, ErrInvalidResponse
		}
		if (n.WorkTitle == nil) != (n.WorkPath == nil) {
			return InboxPage{}, ErrInvalidResponse
		}
		if n.WorkPath != nil {
			parts := strings.Split(*n.WorkPath, "/")
			if len(parts) < 4 || parts[0] != "" || parts[1] != q.Workspace {
				return InboxPage{}, ErrInvalidResponse
			}
			for _, part := range parts[2:] {
				if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "?#:%\\\r\n\t") {
					return InboxPage{}, ErrInvalidResponse
				}
			}
		}
		seen[n.ID] = true
	}
	return *p, nil
}
