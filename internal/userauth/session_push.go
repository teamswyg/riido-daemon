package userauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"
)

func ValidSessionSummary(value string) bool {
	return utf8.ValidString(value) && strings.TrimSpace(value) != "" && len(value) <= 16<<10
}

func (c *Client) SubmitSessionPush(ctx context.Context, grant Credential, target SessionWrite, actor, readGrantID, summary string) (JobStatus, error) {
	var empty JobStatus
	if target.Action != "push" || !ValidSessionWriteOperation("heartbeat", target.Key, target.LeaseID) || !ValidSessionSummary(summary) {
		return empty, failure("UNSAFE_REQUEST")
	}
	digest := sha256.Sum256([]byte(summary))
	target.ContentDigest = hex.EncodeToString(digest[:])
	ticket, err := c.exchangeSessionTicket(ctx, grant, target, actor, readGrantID)
	if err != nil {
		return empty, err
	}
	body, err := json.Marshal(struct {
		SessionWrite
		Summary string `json:"summary"`
	}{target, summary})
	if err != nil {
		return empty, err
	}
	raw, status, err := c.postSessionWrite(ctx, taskControlPlaneOrigin(c.config.Resource)+"/v1/cli/session-push", ticket, body)
	if err != nil {
		return empty, err
	}
	if status == http.StatusConflict {
		var reason struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &reason)
		if reason.Error == "LEASE_LOST" {
			return empty, failure("LEASE_LOST")
		}
		return empty, failure("SESSION_CONFLICT")
	}
	if status == http.StatusNotFound {
		return empty, failure("SESSION_TARGET_NOT_FOUND")
	}
	if status == http.StatusForbidden || status == http.StatusUnauthorized {
		return empty, failure("SESSION_NOT_AUTHORIZED")
	}
	if status != http.StatusOK {
		return empty, failure("SESSION_NOT_CONFIRMED")
	}
	var ack struct {
		ID string `json:"job_id"`
	}
	if json.Unmarshal(raw, &ack) != nil {
		return empty, failure("INVALID_RESPONSE")
	}
	job, err := DecodeJobStatus(raw, ack.ID)
	if err != nil || job.WorkspaceID != target.WorkspaceID || job.WorkID != target.TaskID || job.ThreadID != target.ThreadID {
		return empty, failure("INVALID_RESPONSE")
	}
	return job, nil
}
