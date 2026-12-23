package userauth

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

type SessionWrite struct {
	ContentDigest string `json:"content_digest,omitempty"`
	WorkspaceID   string `json:"workspace_id"`
	TaskID        string `json:"task_id"`
	ThreadID      string `json:"thread_id"`
	Action        string `json:"action"`
	Key           string `json:"idempotency_key"`
	LeaseID       string `json:"lease_id"`
}

func ValidSessionWriteOperation(action, key, lease string) bool {
	if key == "" || len(key) > 128 || strings.Trim(key, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.") != "" {
		return false
	}
	return action == "link" && lease == "" || (action == "heartbeat" || action == "release") && deviceLinkDigest(lease)
}

type SessionLease struct {
	LeaseID   string    `json:"lease_id"`
	State     string    `json:"state"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (c *Client) SubmitSessionWrite(ctx context.Context, grant Credential, t SessionWrite, actor string) (SessionLease, error) {
	var result SessionLease
	if !ValidSessionWriteOperation(t.Action, t.Key, t.LeaseID) {
		return result, failure("UNSAFE_REQUEST")
	}
	ticket, err := c.exchangeSessionTicket(ctx, grant, t, actor, "")
	if err != nil {
		return result, err
	}
	origin := taskControlPlaneOrigin(c.config.Resource)
	body, err := json.Marshal(t)
	if err != nil {
		return result, err
	}
	raw, status, err := c.postSessionWrite(ctx, origin+"/v1/cli/session-leases", ticket, body)
	if err != nil {
		return result, err
	}
	if status == 409 {
		var reason struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &reason)
		if reason.Error == "LEASE_LOST" {
			return result, failure("LEASE_LOST")
		}
		return result, failure("SESSION_CONFLICT")
	}
	if status == http.StatusNotFound {
		return result, failure("SESSION_TARGET_NOT_FOUND")
	}
	if status == 401 || status == 403 {
		return result, failure("SESSION_NOT_AUTHORIZED")
	}
	if status != 200 {
		return result, failure("SESSION_NOT_CONFIRMED")
	}
	if json.Unmarshal(raw, &result) != nil || !deviceLinkDigest(result.LeaseID) || result.ExpiresAt.IsZero() || t.LeaseID != "" && t.LeaseID != result.LeaseID || t.Action == "release" && result.State != "released" || t.Action != "release" && result.State != "active" {
		return SessionLease{}, failure("INVALID_RESPONSE")
	}
	return result, nil
}

func (c *Client) exchangeSessionTicket(ctx context.Context, grant Credential, t SessionWrite, actor, readGrantID string) (string, error) {
	scope := SessionWriteScope
	switch t.Action {
	case "agent-start", "agent-send", "agent-stop":
		scope = AgentExecuteScope
	}
	if c == nil || len(c.config.Scopes) != 1 || c.config.Scopes[0] != scope || grant.Scope != scope || grant.TokenType != "Bearer" || grant.AccessToken == "" || grant.RefreshToken != "" || !threadReadID(actor) || !threadReadID(t.WorkspaceID) || !threadReadID(t.TaskID) || !threadReadID(t.ThreadID) {
		return "", failure("UNSAFE_REQUEST")
	}
	if taskControlPlaneOrigin(c.config.Resource) == "" {
		return "", ErrThreadReadUnsupported
	}
	needsParent := t.Action == "push" || scope == AgentExecuteScope
	if needsParent && !threadReadID(readGrantID) || !needsParent && readGrantID != "" {
		return "", failure("UNSAFE_REQUEST")
	}
	const mutation = `mutation CLISessionTicket($workspaceId:String!,$taskId:String!,$threadId:String!,$action:String!,$idempotencyKey:String!,$leaseId:String!,$expectedUserId:String!,$contentDigest:String,$readSessionId:String){
 createCLISessionWriteTicket(workspaceId:$workspaceId,taskId:$taskId,threadId:$threadId,action:$action,idempotencyKey:$idempotencyKey,leaseId:$leaseId,expectedUserId:$expectedUserId,contentDigest:$contentDigest,readSessionId:$readSessionId)}`
	vars := map[string]string{"workspaceId": t.WorkspaceID, "taskId": t.TaskID, "threadId": t.ThreadID, "action": t.Action, "idempotencyKey": t.Key, "leaseId": t.LeaseID, "expectedUserId": actor}
	if readGrantID != "" {
		vars["readSessionId"] = readGrantID
	}
	if t.ContentDigest != "" {
		vars["contentDigest"] = t.ContentDigest
	}
	body, err := json.Marshal(map[string]any{"query": mutation, "variables": vars})
	if err != nil {
		return "", err
	}
	raw, status, err := c.postSessionWrite(ctx, c.config.Resource+"/graphql", grant.AccessToken, body)
	if err != nil {
		return "", err
	}
	if status == http.StatusUnauthorized {
		return "", oauthError(status, raw)
	}
	var exchange struct {
		Data struct {
			Ticket string `json:"createCLISessionWriteTicket"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	const prefix = "riido_cli_session_v1_"
	if status != 200 || json.Unmarshal(raw, &exchange) != nil || len(exchange.Errors) > 0 || !strings.HasPrefix(exchange.Data.Ticket, prefix) || !deviceLinkRandom(strings.TrimPrefix(exchange.Data.Ticket, prefix)) {
		return "", failure("SESSION_NOT_AUTHORIZED")
	}
	return exchange.Data.Ticket, nil
}

func (c *Client) postSessionWrite(ctx context.Context, endpoint, token string, body []byte) ([]byte, int, error) {
	return c.postSessionWriteLimited(ctx, endpoint, token, body, 16<<10)
}

func (c *Client) postSessionWriteLimited(ctx context.Context, endpoint, token string, body []byte, limit int64, additional ...Credential) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, 0, failure("UNSAFE_REQUEST")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if len(additional) > 0 {
		tokens := make([]string, len(additional))
		for i, g := range additional {
			tokens[i] = g.AccessToken
		}
		req.Header.Set("X-Riido-Work-Authorization", strings.Join(tokens, ","))
	}
	req.Header.Set("Content-Type", "application/json")
	return c.doSessionWrite(req, limit, c.http.Timeout)
}

func (c *Client) doSessionWrite(req *http.Request, limit int64, timeout time.Duration) ([]byte, int, error) {
	client := *c.http
	client.Timeout = timeout
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return nil, 0, failure("HTTP_ERROR")
	}
	defer res.Body.Close()
	// A hidden or missing target has no client-visible response details.
	if res.StatusCode == http.StatusNotFound {
		return nil, res.StatusCode, nil
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, 0, failure("INVALID_RESPONSE")
	}
	return raw, res.StatusCode, nil
}
