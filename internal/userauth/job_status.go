package userauth

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

type JobStatus struct {
	UnappliedSummary string    `json:"unapplied_summary,omitempty"`
	ID               string    `json:"job_id"`
	WorkspaceID      string    `json:"workspace_id"`
	WorkID           string    `json:"work_id"`
	ThreadID         string    `json:"thread_id"`
	State            string    `json:"status"`
	ResultMessageID  string    `json:"result_message_id,omitempty"`
	Reason           string    `json:"reason,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	ExpiresAt        time.Time `json:"expires_at"`
}

func ValidJobID(id string) bool {
	digest, ok := strings.CutPrefix(id, "job_")
	return ok && deviceLinkDigest(digest)
}

func DecodeJobStatus(raw []byte, id string) (JobStatus, error) {
	var job JobStatus
	if !ValidJobID(id) || json.Unmarshal(raw, &job) != nil || job.ID != id || !threadReadID(job.WorkspaceID) || !threadReadID(job.WorkID) || !threadReadID(job.ThreadID) || job.CreatedAt.IsZero() || !job.ExpiresAt.After(job.CreatedAt) {
		return JobStatus{}, failure("INVALID_RESPONSE")
	}
	if job.UnappliedSummary != "" && (job.State != "failed" || job.Reason != "session_forked" || len(job.UnappliedSummary) > 16<<10) {
		return JobStatus{}, failure("INVALID_RESPONSE")
	}
	switch job.State {
	case "queued", "applying", "canceled":
		if job.Reason == "" && job.ResultMessageID == "" {
			return job, nil
		}
	case "applied":
		if job.Reason == "" && threadReadID(job.ResultMessageID) {
			return job, nil
		}
	case "failed":
		if job.ResultMessageID == "" && job.Reason != "" && len(job.Reason) <= 128 && strings.Trim(job.Reason, "abcdefghijklmnopqrstuvwxyz0123456789_") == "" {
			return job, nil
		}
	}
	return JobStatus{}, failure("INVALID_RESPONSE")
}

func (c *Client) CancelJob(ctx context.Context, g Credential, job JobStatus, actor string) (JobStatus, error) {
	if !ValidJobID(job.ID) {
		return JobStatus{}, failure("UNSAFE_REQUEST")
	}
	target := SessionWrite{WorkspaceID: job.WorkspaceID, TaskID: job.WorkID, ThreadID: job.ThreadID, Action: "job-cancel", Key: job.ID}
	ticket, err := c.exchangeSessionTicket(ctx, g, target, actor, "")
	if err != nil {
		return JobStatus{}, err
	}
	body, err := json.Marshal(target)
	if err != nil {
		return JobStatus{}, err
	}
	raw, status, err := c.postSessionWrite(ctx, taskControlPlaneOrigin(c.config.Resource)+"/v1/cli/job-cancel", ticket, body)
	if err != nil {
		return JobStatus{}, err
	}
	switch status {
	case 401, 403:
		return JobStatus{}, failure("SESSION_NOT_AUTHORIZED")
	case 404:
		return JobStatus{}, failure("JOB_NOT_FOUND")
	case 409:
		return JobStatus{}, failure("JOB_ALREADY_STARTED")
	case 200:
		result, err := DecodeJobStatus(raw, job.ID)
		if err != nil || result.State != "canceled" || result.WorkspaceID != job.WorkspaceID || result.WorkID != job.WorkID || result.ThreadID != job.ThreadID {
			return JobStatus{}, failure("INVALID_RESPONSE")
		}
		return result, nil
	default:
		return JobStatus{}, failure("SESSION_NOT_CONFIRMED")
	}
}
