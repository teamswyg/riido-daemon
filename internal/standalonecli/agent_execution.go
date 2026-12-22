package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type AgentExecutionResult struct {
	CommentID      string               `json:"comment_id,omitempty"`
	ViaComment     bool                 `json:"via_comment,omitempty"`
	AgentName      string               `json:"agent_name,omitempty"`
	PreviewOffline bool                 `json:"-"`
	WorkspaceID    string               `json:"workspace_id"`
	TeamID         string               `json:"team_id"`
	Action         string               `json:"action"`
	DryRun         bool                 `json:"dry_run"`
	Execution      userauth.AgentResult `json:"execution"`
}

func (s *Service) ExecuteAgent(ctx context.Context, in userauth.AgentExecution, dry bool) (AgentExecutionResult, error) {
	var actor, parent string
	var result AgentExecutionResult
	if !s.manager.SupportsTaskReads() {
		return result, userauth.ErrThreadReadUnsupported
	}
	q := userapi.WorkReferenceRequest{Reference: in.TaskID, WorkspaceID: in.WorkspaceID, TeamID: in.TeamID, LocatorVersion: 2}
	if !in.Valid() || !q.Valid() {
		return result, userapi.ErrInvalidRequest
	}
	err := s.manager.WithReadSession(ctx, func(c userauth.SessionReadClient) error {
		reader := userapi.Reader{Endpoint: s.reader.Endpoint, Client: c}
		who, err := reader.Whoami(ctx)
		if err != nil {
			return err
		}
		actor = who.ID
		target, err := reader.ResolveWorkReference(ctx, q)
		if err != nil {
			return err
		}
		if target.TeamID == nil || *target.TeamID != in.TeamID || (target.ComponentType != "task" && target.ComponentType != "subtask") {
			return userapi.ErrInvalidRequest
		}
		w, task := target.WorkspaceID, target.ID
		in.TaskID = task
		preview := userauth.AgentResult{TaskID: task, AgentID: in.AgentID, ThreadID: in.ThreadID, AssignmentID: in.AssignmentID, RunID: in.RunID}
		if in.Action == "agent-start" {
			detail, err := (userapi.AgentReader{Client: c}).Show(ctx, w, task, in.AgentID)
			if err != nil {
				return err
			}
			// A confirmed retry may return an existing receipt even after disconnect.
			result.PreviewOffline = dry && !detail.Agent.Callable
		} else {
			history, err := (userapi.ThreadReader{Client: c}).List(ctx, w, task)
			if err != nil {
				return err
			}
			t, err := agentExecutionTarget(history.Threads, actor, in, dry)
			if err != nil {
				return err
			}
			preview.State, preview.Status = t.AssignmentState, t.WorkStatus
		}
		if !dry {
			parent, err = c.ReadGrantID()
			if err != nil {
				return err
			}
		}
		result.ViaComment, result.AgentName = in.ViaComment, in.AgentName
		result.WorkspaceID, result.TeamID = w, in.TeamID
		result.Action, result.DryRun, result.Execution = in.Action, dry, preview
		return nil
	})
	if err != nil || dry {
		return result, err
	}
	err = s.withWriteApproval(ctx, userauth.AgentExecuteScope, result.WorkspaceID, parent, func(c *userauth.Client, g userauth.Credential) error {
		if in.ViaComment {
			id, e := c.RequestAgentMention(ctx, g, in, actor, parent)
			result.CommentID = id
			return e
		}
		v, e := c.ExecuteAgent(ctx, g, in, actor, parent)
		result.Execution = v
		return e
	})
	return result, err
}

// Validate against the same task history used for the preview, before acquiring
// write access. A confirmed send can recover a receipt from its original parent.
// Only the server can match a confirmed stop retry to a saved request key.
// Keep previews, unrelated actors and mismatched execution IDs fail-closed.
func agentExecutionTarget(threads []userapi.ThreadSummary, actor string, in userauth.AgentExecution, dry bool) (userapi.ThreadIdentity, error) {
	var target userapi.ThreadIdentity
	for _, t := range threads {
		if t.TaskID != in.TaskID || t.AgentID != in.AgentID {
			continue
		}
		if t.ParentThreadID == in.ThreadID && t.ThreadID != in.ThreadID && (dry || in.Action == "agent-stop") {
			return userapi.ThreadIdentity{}, userapi.ErrThreadNotRetained
		}
		if t.ThreadID == in.ThreadID && t.RequestedBy == actor && t.AssignmentID == in.AssignmentID && t.RunID == in.RunID {
			target = t.ThreadIdentity
		}
	}
	switch target.AssignmentState {
	case "running", "queued", "waiting_for_user":
		return target, nil
	case "stopped", "stopping":
		if !dry && in.Action == "agent-stop" {
			return target, nil
		}
	}
	return userapi.ThreadIdentity{}, userapi.ErrThreadNotRetained
}
