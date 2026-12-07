package userauth

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

const (
	CommentWriteScope = "comment:write"
	SessionWriteScope = "session:write"
	WorkWriteScope    = "work:write"
)

func IsWriteScope(value string) bool {
	return value == CommentWriteScope || value == SessionWriteScope || value == WorkWriteScope
}

type CommentWrite struct {
	ComponentID    string `json:"componentId"`
	TeamID         string `json:"teamId"`
	ExpectedUserID string `json:"expectedUserId"`
	Body           string `json:"body"`
	Key            string `json:"idempotencyKey"`
}

// A scope-specific client accepts only its fixed GraphQL operation. The
// authorization is never added to the read-session store.
func (c *Client) SubmitComment(ctx context.Context, grant Credential, input CommentWrite) (string, error) {
	if len(c.config.Scopes) != 1 || c.config.Scopes[0] != CommentWriteScope || grant.Scope != CommentWriteScope || grant.TokenType != "Bearer" || grant.AccessToken == "" || grant.RefreshToken != "" {
		return "", failure("INVALID_RESPONSE")
	}
	const mutation = `mutation CLIAddCommentOnce($componentId:String!,$teamId:String!,$body:String!,$expectedUserId:String!,$idempotencyKey:String!) {
        addComponentCommentOnce(componentId:$componentId,teamId:$teamId,body:$body,expectedUserId:$expectedUserId,idempotencyKey:$idempotencyKey)
    }`
	payload, err := json.Marshal(struct {
		Query     string       `json:"query"`
		Variables CommentWrite `json:"variables"`
	}{mutation, input})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.config.Resource+"/graphql", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+grant.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return "", failure("COMMENT_NOT_CONFIRMED")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 16<<10+1))
	if err != nil || len(raw) > 16<<10 {
		return "", failure("COMMENT_NOT_CONFIRMED")
	}
	if res.StatusCode != http.StatusOK {
		return "", oauthError(res.StatusCode, raw)
	}
	var out struct {
		Data struct {
			ID string `json:"addComponentCommentOnce"`
		} `json:"data"`
		Errors []struct {
			Extensions struct {
				Code string `json:"code"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return "", failure("COMMENT_NOT_CONFIRMED")
	}
	if len(out.Errors) > 0 {
		switch out.Errors[0].Extensions.Code {
		case "authentication_required", "permission_denied", "not_found":
			return "", failure("COMMENT_DENIED")
		case "invalid_request", "conflict", "already_exists":
			return "", failure("COMMENT_INVALID")
		}
		return "", failure("COMMENT_NOT_CONFIRMED")
	}
	if len(out.Data.ID) < 8 || len(out.Data.ID) > 64 || strings.Trim(out.Data.ID, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
		return "", failure("COMMENT_NOT_CONFIRMED")
	}
	return out.Data.ID, nil
}
