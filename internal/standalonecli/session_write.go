package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type SessionWriteResult struct {
	WorkspaceID string                 `json:"workspace_id"`
	WorkID      string                 `json:"work_id"`
	ThreadID    string                 `json:"thread_id"`
	AccountID   string                 `json:"account_id"`
	Action      string                 `json:"action"`
	Key         string                 `json:"idempotency_key"`
	DryRun      bool                   `json:"dry_run"`
	Job         *userauth.JobStatus    `json:"job,omitempty"`
	Lease       *userauth.SessionLease `json:"lease,omitempty"`
}

func (s *Service) ChangeExternalSession(ctx context.Context, workspace, work, team, thread, action, key, lease, summary string, dry, wait bool) (SessionWriteResult, error) {
	validationAction := action
	if action == "push" {
		validationAction = "heartbeat"
	}
	if (action == "push") != userauth.ValidSessionSummary(summary) || (action != "push" && (summary != "" || wait)) || !userauth.ValidSessionWriteOperation(validationAction, key, lease) || thread != "" && !userapi.ValidThreadReadID(thread) {
		return SessionWriteResult{}, userapi.ErrInvalidRequest
	}
	var readGrantID string
	result, err := readCPWorkReference(ctx, s, workspace, work, []string{team}, userauth.ErrThreadReadUnsupported, func(ctx context.Context, client userauth.SessionReadClient, w, task string) (SessionWriteResult, error) {
		person, err := (userapi.Reader{Endpoint: s.reader.Endpoint, Client: client}).Whoami(ctx)
		if err != nil {
			return SessionWriteResult{}, err
		}
		threads, err := (userapi.ThreadReader{Client: client}).List(ctx, w, task)
		if err != nil {
			return SessionWriteResult{}, err
		}
		if thread == "" && len(threads.Threads) == 1 {
			thread = threads.Threads[0].ThreadID
		}
		if thread == "" {
			return SessionWriteResult{}, userapi.ErrAmbiguousWorkReference
		}
		for _, v := range threads.Threads {
			if v.ThreadID == thread && v.TaskID == task {
				if !dry {
					readGrantID, err = client.ReadGrantID()
					if err != nil {
						return SessionWriteResult{}, err
					}
				}
				return SessionWriteResult{WorkspaceID: w, WorkID: task, ThreadID: thread, AccountID: person.ID, Action: action, Key: key, DryRun: dry}, nil
			}
		}
		return SessionWriteResult{}, userapi.ErrThreadNotRetained
	})
	if err != nil || dry {
		return result, err
	}
	err = s.withWriteApproval(ctx, userauth.SessionWriteScope, result.WorkspaceID, readGrantID, func(c *userauth.Client, g userauth.Credential) error {
		target := userauth.SessionWrite{WorkspaceID: result.WorkspaceID, TaskID: result.WorkID, ThreadID: result.ThreadID, Action: action, Key: key, LeaseID: lease}
		if action == "push" {
			job, err := c.SubmitSessionPush(ctx, g, target, result.AccountID, readGrantID, summary)
			if err == nil {
				result.Job = &job
			}
			return err
		}
		saved, err := c.SubmitSessionWrite(ctx, g, target, result.AccountID)
		if err == nil {
			result.Lease = &saved
		}
		return err
	})
	if err == nil && wait && result.Job != nil {
		job, waitErr := s.Job(ctx, result.Job.ID, "wait", false)
		if waitErr != nil {
			return result, waitErr
		}
		result.Job = &job
	}
	return result, err
}
