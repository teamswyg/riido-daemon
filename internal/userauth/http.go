package userauth

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const responseLimit = 1 << 20

func (c *Client) formRequest(ctx context.Context, endpoint string, form url.Values, result any) error {
	form.Set("client_id", c.config.ClientID)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return failure("INVALID_CONFIG")
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	kind := form.Get("grant_type")
	if c.config.Rolling && endpoint == c.config.Endpoints.TokenURL && (kind == refreshRecoveryGrant || kind == sessionRenewalGrant || kind == "authorization_code" && form.Get("installation_signature") != "") {
		request.Header.Set("Riido-Cli-Session", "rolling-v1")
	}
	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &Error{Code: "HTTP_ERROR", Retryable: true}
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, responseLimit+1))
	if err != nil || len(body) > responseLimit {
		return failure("INVALID_RESPONSE")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if kind == sessionRenewalGrant && response.StatusCode == http.StatusBadRequest {
			var reply struct {
				Code string `json:"error"`
			}
			if json.Unmarshal(body, &reply) == nil && reply.Code == "unsupported_grant_type" {
				return errUnsupportedSession
			}
		}
		return oauthError(response.StatusCode, body)
	}
	if result == nil {
		return nil
	}
	if err := json.Unmarshal(body, result); err != nil {
		return failure("INVALID_RESPONSE")
	}
	return nil
}

func oauthError(status int, body []byte) error {
	var payload struct {
		Code string `json:"error"`
	}
	_ = json.Unmarshal(body, &payload)
	// Keep provider text private. An unavailable policy is not an expired login.
	if status == http.StatusServiceUnavailable && payload.Code == "installation_policy_unknown" {
		return &Error{Code: "INSTALLATION_POLICY_UNKNOWN", StatusCode: status, Retryable: true}
	}
	if status == http.StatusForbidden && payload.Code == "installation_blocked" {
		return &Error{Code: "INSTALLATION_BLOCKED", StatusCode: status}
	}
	// A transient response cannot establish revocation, even if a proxy
	// or upstream returned a conflicting OAuth error in its body.
	if status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= http.StatusInternalServerError {
		return &Error{Code: "HTTP_ERROR", StatusCode: status, Retryable: true}
	}
	if payload.Code == "invalid_grant" || payload.Code == "invalid_token" {
		return &Error{Code: "REAUTH_REQUIRED", StatusCode: status}
	}
	return &Error{Code: "REQUEST_REJECTED", StatusCode: status}
}
