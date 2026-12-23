package userapi

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Read the live editor revision. The task timestamp alone does not capture browser edits.
func (r Reader) WorkBodyRevision(ctx context.Context, team, task string) (string, error) {
	body, err := r.readDocument(ctx, team, "component", task)
	return body.Revision, err
}

type DocumentBody struct {
	SourceHTMLChars *int            `json:"source_html_chars,omitempty"`
	Markdown        json.RawMessage `json:"markdown,omitempty"`
	Empty           *bool           `json:"isEmpty,omitempty"`
	Warnings        []string        `json:"warnings,omitempty"`
	Format          string          `json:"format,omitempty"`
	Success         bool            `json:"success"`
	Team            string          `json:"team_id"`
	Resource        string          `json:"resource_id"`
	Kind            string          `json:"resource_type"`
	Revision        string          `json:"revision"`
	DocumentID      string          `json:"document_id"`
	Content         *string         `json:"content"`
}

func (r Reader) DocumentBody(ctx context.Context, team, kind, resource string, representation ...string) (DocumentBody, error) {
	body, err := r.readDocument(ctx, team, kind, resource, representation...)
	if err != nil {
		return DocumentBody{}, err
	}
	if !ValidThreadReadID(body.DocumentID) || body.Content == nil {
		return DocumentBody{}, ErrInvalidResponse
	}
	return body, nil
}

func (r Reader) readDocument(ctx context.Context, team, kind, task string, representation ...string) (DocumentBody, error) {
	if !ValidThreadReadID(team) || !ValidThreadReadID(task) || (kind != "component" && kind != "meeting" && kind != "intake" && kind != "backlog") {
		return DocumentBody{}, ErrInvalidRequest
	}
	endpoint := strings.TrimSuffix(r.Endpoint, "/graphql") + "/teams/" + url.PathEscape(team) + "/documents/" + kind + "/" + url.PathEscape(task) + "/body"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return DocumentBody{}, err
	}
	md := len(representation) > 0 && representation[0] == "readonly_markdown"
	if md {
		req.Header.Set("X-Riido-Representation", "readonly_markdown")
	} else {
		req.Header.Set("X-Riido-Representation", "html_with_markdown")
	}
	resp, err := r.Client.DoRead(ctx, req)
	if err != nil {
		return DocumentBody{}, err
	}
	if resp == nil || resp.Body == nil {
		return DocumentBody{}, ErrInvalidResponse
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusTooManyRequests:
		return DocumentBody{}, ErrRateLimited
	case http.StatusConflict:
		return DocumentBody{}, ErrConflict
	case http.StatusUnauthorized:
		return DocumentBody{}, ErrAuthentication
	case http.StatusForbidden:
		return DocumentBody{}, ErrPermission
	case http.StatusNotFound:
		return DocumentBody{}, ErrNotFound
	default:
		return DocumentBody{}, ErrUnavailable
	}
	const docReadLimit = 16 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, docReadLimit+1))
	var body DocumentBody
	if err != nil || len(data) > docReadLimit || json.Unmarshal(data, &body) != nil || !body.Success || body.Team != team || body.Resource != task || body.Kind != kind || len(body.Revision) != 64 {
		return DocumentBody{}, ErrInvalidResponse
	}
	if md && (body.Format != "readonly_markdown" || body.SourceHTMLChars != nil && *body.SourceHTMLChars < 0) {
		return DocumentBody{}, ErrInvalidResponse
	}
	if !md {
		body.SourceHTMLChars = nil
	}
	if _, err = hex.DecodeString(body.Revision); err != nil || strings.ToLower(body.Revision) != body.Revision {
		return DocumentBody{}, ErrInvalidResponse
	}
	return body, nil
}
