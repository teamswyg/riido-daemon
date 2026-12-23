package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type AgentExecutionResult struct {
	*userauth.CommentReceipt
	Success            bool                 `json:"success,omitempty"`
	StatusCode         int                  `json:"status_code,omitempty"`
	ComponentID        string               `json:"component_id,omitempty"`
	AgentID            string               `json:"agent_id,omitempty"`
	Message            string               `json:"message,omitempty"`
	Data               map[string]string    `json:"data,omitempty"`
	CommentDataWarning string               `json:"commentDataWarning,omitempty"`
	CommentID          string               `json:"comment_id,omitempty"`
	ViaComment         bool                 `json:"via_comment,omitempty"`
	AgentName          string               `json:"agent_name,omitempty"`
	PreviewOffline     bool                 `json:"-"`
	WorkspaceID        string               `json:"workspace_id"`
	TeamID             string               `json:"team_id"`
	Action             string               `json:"action"`
	DryRun             bool                 `json:"dry_run"`
	Execution          userauth.AgentResult `json:"execution"`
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
			ctx, receipt := userauth.WithAgentCommentReceipt(ctx)
			id, e := c.RequestAgentMention(ctx, g, in, actor, parent)
			if e == nil {
				result.setCommentResult(id, receipt)
			}
			return e
		}
		v, e := c.ExecuteAgent(ctx, g, in, actor, parent)
		result.Execution = v
		return e
	})
	return result, err
}

func (r *AgentExecutionResult) setCommentResult(id string, receipt *userauth.CommentReceipt) {
	r.CommentID = id
	if id == "" || receipt == nil || receipt.ID != id || receipt.Status != 201 || receipt.ParentCommentID != nil {
		r.CommentDataWarning = "댓글 ID를 받았지만 저장 시점의 상태를 확인할 수 없습니다."
		return
	}
	r.CommentReceipt = receipt
	r.Success, r.StatusCode = true, receipt.Status
	r.ComponentID, r.AgentID = r.Execution.TaskID, r.Execution.AgentID
	r.Data = map[string]string{"commentId": id}
	r.Message = "작업 댓글로 에이전트에게 요청했습니다."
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
