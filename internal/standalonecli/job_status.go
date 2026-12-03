package standalonecli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) jobRead(ctx context.Context, id string, identify bool, parent *string) (userauth.JobStatus, string, error) {
	var job userauth.JobStatus
	var actor string
	if !userauth.ValidJobID(id) {
		return job, actor, userapi.ErrInvalidRequest
	}
	err := s.manager.WithReadSession(ctx, func(session userauth.SessionReadClient) error {
		body, _ := json.Marshal(map[string]string{"job_id": id})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.origin+"/oauth/cli/job-status", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := session.DoRead(ctx, req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		switch res.StatusCode {
		case http.StatusNotFound:
			return userapi.ErrNotFound
		case http.StatusUnauthorized, http.StatusForbidden:
			return &userauth.Error{Code: "SESSION_NOT_AUTHORIZED"}
		case http.StatusOK:
		default:
			return &userauth.Error{Code: "JOB_UNAVAILABLE"}
		}
		const readLimit = (16<<10)*6 + (4 << 10) // allow JSON-escaped unapplied summaries
		raw, err := io.ReadAll(io.LimitReader(res.Body, readLimit+1))
		if err != nil || len(raw) > readLimit {
			return &userauth.Error{Code: "INVALID_RESPONSE"}
		}
		job, err = userauth.DecodeJobStatus(raw, id)
		if err != nil || !identify {
			return err
		}
		user, err := (userapi.Reader{Endpoint: s.reader.Endpoint, Client: session}).Whoami(ctx)
		if err == nil {
			actor = user.ID
			if parent != nil {
				*parent, err = session.ReadGrantID()
			}
		}
		return err
	})
	if err != nil {
		return userauth.JobStatus{}, "", err
	}
	return job, actor, nil
}

func (s *Service) Job(ctx context.Context, id, action string, dry bool) (userauth.JobStatus, error) {
	if (action != "status" && action != "cancel" && action != "wait") || dry && action != "cancel" {
		return userauth.JobStatus{}, userapi.ErrInvalidRequest
	}
	var parent string
	var capture *string
	if action == "cancel" && !dry {
		capture = &parent
	}
	job, actor, err := s.jobRead(ctx, id, action == "cancel" || action == "wait", capture)
	if err != nil || action == "status" || dry {
		return job, err
	}
	if action == "cancel" {
		if job.State == "canceled" {
			return job, nil
		}
		if job.State != "queued" {
			return userauth.JobStatus{}, &userauth.Error{Code: "JOB_ALREADY_STARTED"}
		}
		err = s.withWriteApproval(ctx, userauth.SessionWriteScope, job.WorkspaceID, parent, func(c *userauth.Client, g userauth.Credential) error {
			var e error
			job, e = c.CancelJob(ctx, g, job, actor)
			return e
		})
		if err != nil {
			return userauth.JobStatus{}, err
		}
		return job, nil
	}
	// Release the protected credential lock between polls so logout can proceed.
	for job.State == "queued" || job.State == "applying" {
		select {
		case <-ctx.Done():
			return userauth.JobStatus{}, ctx.Err()
		case <-time.After(2 * time.Second):
		}
		var current string
		job, current, err = s.jobRead(ctx, id, true, nil)
		if err != nil {
			return userauth.JobStatus{}, err
		}
		if current != actor {
			return userauth.JobStatus{}, userauth.ErrLoggedOut
		}
	}
	return job, nil
}
