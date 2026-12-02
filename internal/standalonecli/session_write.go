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
	Lease       *userauth.SessionLease `json:"lease,omitempty"`
}

func (s *Service) ChangeExternalSession(ctx context.Context, workspace, work, team, thread, action, key, lease string, dry bool) (SessionWriteResult, error) {
	if !userauth.ValidSessionWriteOperation(action, key, lease) || thread != "" && !userapi.ValidThreadReadID(thread) {
		return SessionWriteResult{}, userapi.ErrInvalidRequest
	}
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
				return SessionWriteResult{w, task, thread, person.ID, action, key, dry, nil}, nil
			}
		}
		return SessionWriteResult{}, userapi.ErrThreadNotRetained
	})
	if err != nil || dry {
		return result, err
	}
	err = s.withWriteApproval(ctx, userauth.SessionWriteScope, func(c *userauth.Client, g userauth.Credential) error {
		saved, err := c.SubmitSessionWrite(ctx, g, userauth.SessionWrite{WorkspaceID: result.WorkspaceID, TaskID: result.WorkID, ThreadID: result.ThreadID, Action: action, Key: key, LeaseID: lease}, result.AccountID)
		if err == nil {
			result.Lease = &saved
		}
		return err
	})
	return result, err
}
