package userapi

import (
	"context"
	"encoding/json"
)

type WorkTemplatesRequest struct {
	WorkspaceID string `json:"workspace"`
	TeamID      string `json:"team"`
	TemplateID  string `json:"template,omitempty"`
}

func (q WorkTemplatesRequest) Valid() bool {
	return len(q.WorkspaceID) <= 64 && len(q.TeamID) <= 64 && len(q.TemplateID) <= 64 && ValidThreadReadID(q.WorkspaceID) && ValidThreadReadID(q.TeamID) && (q.TemplateID == "" || ValidThreadReadID(q.TemplateID))
}

type WorkTemplate struct {
	ID                string          `json:"id"`
	Name              string          `json:"name"`
	CategoryID        string          `json:"categoryId"`
	CategoryName      string          `json:"categoryName"`
	TemplateContext   string          `json:"templateContext"`
	TemplateOrder     int             `json:"templateOrder"`
	CategoryOrder     int             `json:"categoryOrder"`
	CategoryIsDefault bool            `json:"categoryIsDefault"`
	CategoryCreatedAt string          `json:"categoryCreatedAt"`
	CategoryUpdatedAt string          `json:"categoryUpdatedAt"`
	CreatedAt         string          `json:"createdAt"`
	CreatedBy         *string         `json:"createdBy"`
	CreatedByID       *string         `json:"createdById"`
	UpdatedAt         string          `json:"updatedAt"`
	LastUpdatedBy     *string         `json:"lastUpdatedBy"`
	LastUpdatedByID   *string         `json:"lastUpdatedById"`
	DocumentID        *string         `json:"documentId"`
	Format            string          `json:"format,omitempty"`
	Content           json.RawMessage `json:"content,omitempty"`
}

func (r Reader) WorkTemplates(ctx context.Context, q WorkTemplatesRequest) ([]WorkTemplate, error) {
	if !q.Valid() {
		return nil, ErrInvalidRequest
	}
	const fields = "id name categoryId categoryName templateContext templateOrder categoryOrder categoryIsDefault categoryCreatedAt categoryUpdatedAt createdAt createdBy createdById updatedAt lastUpdatedBy lastUpdatedById documentId"
	const list = `query RiidoCLIWorkTemplates($workspace:String!,$team:String!){getCLIWorkTemplates(workspaceId:$workspace,teamId:$team){` + fields + `}}`
	const get = `query RiidoCLIWorkTemplate($workspace:String!,$team:String!,$template:String!){getCLIWorkTemplates(workspaceId:$workspace,teamId:$team,templateId:$template){` + fields + ` format content}}`
	query := list
	if q.TemplateID != "" {
		query = get
	}
	var data struct {
		Items []WorkTemplate `json:"getCLIWorkTemplates"`
	}
	if err := r.read(ctx, query, q, &data); err != nil {
		return nil, err
	}
	if data.Items == nil || q.TemplateID != "" && len(data.Items) != 1 {
		return nil, ErrInvalidResponse
	}
	seen := make(map[string]bool, len(data.Items))
	for _, item := range data.Items {
		if !ValidThreadReadID(item.ID) || seen[item.ID] || !ValidThreadReadID(item.CategoryID) || item.Name == "" || item.CreatedAt == "" || item.UpdatedAt == "" || item.CategoryCreatedAt == "" || item.CategoryUpdatedAt == "" {
			return nil, ErrInvalidResponse
		}
		seen[item.ID] = true
		if q.TemplateID != "" {
			var doc struct {
				Type string `json:"type"`
			}
			if item.ID != q.TemplateID || item.Format != "tiptap_json" || json.Unmarshal(item.Content, &doc) != nil || doc.Type != "doc" {
				return nil, ErrInvalidResponse
			}
		}
	}
	return data.Items, nil
}
