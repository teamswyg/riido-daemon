package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type RunResult struct {
	WorkspaceID string           `json:"workspace_id"`
	WorkID      string           `json:"work_id"`
	ThreadID    string           `json:"thread_id"`
	AccountID   string           `json:"account_id"`
	DryRun      bool             `json:"dry_run,omitempty"`
	Record      userauth.RunView `json:"record"`
}

func (s *Service) RunRecord(ctx context.Context, workspace, work, team, thread, action, key, lease string, in userauth.RunInput, dry bool) (RunResult, error) {
	if !userapi.ValidThreadReadID(thread) {
		return RunResult{}, userapi.ErrInvalidRequest
	}
	var parent string
	result, err := readCPWorkReference(ctx, s, workspace, work, []string{team}, userauth.ErrThreadReadUnsupported, func(ctx context.Context, c userauth.SessionReadClient, w, task string) (RunResult, error) {
		if action != "run-brief-get" && !dry {
			id, e := c.ReadGrantID()
			if e != nil {
				return RunResult{}, e
			}
			parent = id
		}
		who, err := (userapi.Reader{Endpoint: s.reader.Endpoint, Client: c}).Whoami(ctx)
		if err != nil {
			return RunResult{}, err
		}
		view, err := s.readRunRecord(ctx, c, w, task, thread)
		if err != nil {
			return RunResult{}, err
		}
		return RunResult{w, task, thread, who.ID, dry, view}, nil
	})
	if err != nil || action == "run-brief-get" {
		return result, err
	}
	in.RunID = result.Record.RunID
	if !in.Valid(action) || !userauth.ValidSessionWriteOperation("heartbeat", key, lease) {
		return RunResult{}, userapi.ErrInvalidRequest
	}
	if dry && in.IfVersion != nil && *in.IfVersion != result.Record.Version {
		return result, userauth.ErrBriefVersion
	}
	if dry {
		return result, nil
	}
	err = s.withWriteApproval(ctx, userauth.SessionWriteScope, result.WorkspaceID, parent, func(c *userauth.Client, g userauth.Credential) error {
		v, e := c.WriteRunRecord(ctx, g, userauth.SessionWrite{WorkspaceID: result.WorkspaceID, TaskID: result.WorkID, ThreadID: result.ThreadID, Action: action, Key: key, LeaseID: lease}, result.AccountID, in)
		result.Record = v
		return e
	})
	return result, err
}
