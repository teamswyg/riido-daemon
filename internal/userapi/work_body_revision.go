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
	endpoint := strings.TrimSuffix(r.Endpoint, "/graphql") + "/teams/" + url.PathEscape(team) + "/documents/component/" + url.PathEscape(task) + "/body"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	resp, err := r.Client.DoRead(ctx, req)
	if err != nil {
		return "", err
	}
	if resp == nil || resp.Body == nil {
		return "", ErrInvalidResponse
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusTooManyRequests:
		return "", ErrRateLimited
	case http.StatusConflict:
		return "", ErrConflict
	case http.StatusUnauthorized:
		return "", ErrAuthentication
	case http.StatusForbidden:
		return "", ErrPermission
	case http.StatusNotFound:
		return "", ErrNotFound
	default:
		return "", ErrUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	var body struct {
		Success  bool
		Team     string `json:"team_id"`
		Resource string `json:"resource_id"`
		Kind     string `json:"resource_type"`
		Revision string
	}
	if err != nil || len(data) > maxBodyBytes || json.Unmarshal(data, &body) != nil || !body.Success || body.Team != team || body.Resource != task || body.Kind != "component" || len(body.Revision) != 64 {
		return "", ErrInvalidResponse
	}
	if _, err = hex.DecodeString(body.Revision); err != nil || strings.ToLower(body.Revision) != body.Revision {
		return "", ErrInvalidResponse
	}
	return body.Revision, nil
}
