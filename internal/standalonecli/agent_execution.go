package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type AgentExecutionResult struct {
	WorkspaceID string               `json:"workspace_id"`
	TeamID      string               `json:"team_id"`
	Action      string               `json:"action"`
	DryRun      bool                 `json:"dry_run"`
	Execution   userauth.AgentResult `json:"execution"`
}

func (s *Service) ExecuteAgent(ctx context.Context, in userauth.AgentExecution, dry bool) (AgentExecutionResult, error) {
	var actor, parent string
	var teams []string
	if ref, err := contextcli.ParseWorkRef(in.TaskID); err == nil && ref.Kind == contextcli.WorkRefKey {
		teams = []string{in.TeamID}
	}
	result, err := readCPWorkReference(ctx, s, in.WorkspaceID, in.TaskID, teams, userauth.ErrThreadReadUnsupported, func(ctx context.Context, c userauth.SessionReadClient, w, task string) (AgentExecutionResult, error) {
		var empty AgentExecutionResult
		if w != in.WorkspaceID {
			return empty, userapi.ErrInvalidRequest
		}
		in.TaskID = task
		if !in.Valid() {
			return empty, userapi.ErrInvalidRequest
		}
		reader := userapi.Reader{Endpoint: s.reader.Endpoint, Client: c}
		who, err := reader.Whoami(ctx)
		if err != nil {
			return empty, err
		}
		actor = who.ID
		if _, err = reader.WorkV2(ctx, userapi.WorkLocator{WorkspaceID: w, TeamID: &in.TeamID, ID: task, ComponentType: "task"}); err != nil {
			return empty, err
		}
		preview := userauth.AgentResult{TaskID: task, AgentID: in.AgentID, ThreadID: in.ThreadID, AssignmentID: in.AssignmentID, RunID: in.RunID}
		if in.Action == "agent-start" {
			if _, err := (userapi.AgentReader{Client: c}).Show(ctx, w, task, in.AgentID); err != nil {
				return empty, err
			}
		} else {
			view, err := (userapi.ThreadReader{Client: c}).Show(ctx, w, task, in.ThreadID)
			if err != nil {
				return empty, err
			}
			t := view.Thread
			if t.RequestedBy != actor || t.AgentID != in.AgentID || t.RunID != in.RunID || t.AssignmentID != in.AssignmentID {
				return empty, userapi.ErrThreadNotRetained
			}
			preview.State, preview.Status = t.AssignmentState, t.WorkStatus
		}
		if !dry {
			parent, err = c.ReadGrantID()
			if err != nil {
				return empty, err
			}
		}
		return AgentExecutionResult{WorkspaceID: w, TeamID: in.TeamID, Action: in.Action, DryRun: dry, Execution: preview}, nil
	})
	if err != nil || dry {
		return result, err
	}
	err = s.withWriteApproval(ctx, userauth.AgentExecuteScope, result.WorkspaceID, parent, func(c *userauth.Client, g userauth.Credential) error {
		v, e := c.ExecuteAgent(ctx, g, in, actor, parent)
		result.Execution = v
		return e
	})
	return result, err
}
