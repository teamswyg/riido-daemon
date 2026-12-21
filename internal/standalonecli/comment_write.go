package standalonecli

import (
	"context"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type CommentResult struct {
	*userauth.CommentReceipt
	ComponentID        string `json:"component_id,omitempty"`
	StatusCode         int    `json:"status_code,omitempty"`
	Success            bool   `json:"success,omitempty"`
	CommentDataWarning string `json:"commentDataWarning,omitempty"`
	InputFormat        string `json:"input_format,omitempty"`
	Emoji              string `json:"emoji,omitempty"`
	WorkID             string `json:"work_id"`
	TeamID             string `json:"team_id"`
	AccountID          string `json:"account_id"`
	Key                string `json:"idempotency_key"`
	DryRun             bool   `json:"dry_run"`
	TargetCommentID    string `json:"target_comment_id,omitempty"`
	ParentID           string `json:"parent_id,omitempty"`
	Action             string `json:"action,omitempty"`
	CommentID          string `json:"comment_id,omitempty"`
}

func (s *Service) ChangeComment(ctx context.Context, work, team, workspace string, change userauth.CommentWrite, dryRun bool) (CommentResult, error) {
	body, key := change.Body, change.Key
	var result CommentResult
	var parent string
	if change.InputFormat != "" && (change.Scope() != userauth.CommentWriteScope || change.InputFormat != "html" && change.InputFormat != "text") {
		return result, userapi.ErrInvalidRequest
	}
	writesBody := change.Action != "DELETE" && change.Action != "REACT"
	if (change.Action == "REACT") != (change.Emoji != "") || len(change.Emoji) > 128 || strings.TrimSpace(change.Emoji) != change.Emoji {
		return result, userapi.ErrInvalidRequest
	}
	if change.Scope() == "" || (writesBody && strings.TrimSpace(body) == "") || (!writesBody && body != "") || len(body) > 128<<10 || key == "" || strings.TrimSpace(key) != key || len(key) > 128 {
		return result, userapi.ErrInvalidRequest
	}
	switch change.Action {
	case "REPLY":
		if !userapi.ValidThreadReadID(change.ParentID) || change.CommentID != "" {
			return result, userapi.ErrInvalidRequest
		}
	case "UPDATE", "DELETE", "REACT":
		if !userapi.ValidThreadReadID(change.CommentID) || change.ParentID != "" {
			return result, userapi.ErrInvalidRequest
		}
	case "ADD", "":
		if change.ParentID != "" || change.CommentID != "" {
			return result, userapi.ErrInvalidRequest
		}
	}
	ref, bad := contextcli.ParseWorkRef(work)
	if change.WorkspaceLocator {
		ref, bad = contextcli.ParseWorkspaceWorkRef(work)
	}
	if bad != nil {
		return result, userapi.ErrInvalidRequest
	}
	err := s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		reader := userapi.Reader{Endpoint: s.origin + "/graphql", Client: client}
		person, err := reader.Whoami(ctx)
		if err != nil {
			return err
		}
		if change.WorkspaceLocator {
			if change.Action != "ADD" && change.Action != "REPLY" {
				return userapi.ErrInvalidRequest
			}
			resolved, e := reader.ResolveWorkReference(ctx, userapi.WorkReferenceRequest{LocatorVersion: 2, Reference: ref.Value, WorkspaceID: workspace, TeamID: team, WorkURL: s.workURL})
			if e != nil {
				return e
			}
			loc := resolved.Locator()
			if loc.WorkspaceID != workspace {
				return userapi.ErrPermission
			}
			work = loc.ID
			if loc.TeamID == nil {
				if team != "" || loc.ComponentType != "project" && loc.ComponentType != "milestone" {
					return userapi.ErrInvalidRequest
				}
			} else {
				team = *loc.TeamID
			}
		} else {
			if ref.Kind == contextcli.WorkRefKey {
				target, err := reader.ResolveWorkReference(ctx, userapi.WorkReferenceRequest{Reference: ref.Value, TeamID: team, WorkspaceID: workspace})
				if err != nil {
					return err
				}
				if target.TeamID == nil {
					return userapi.ErrInvalidRequest
				}
				work, team, workspace = target.ID, *target.TeamID, target.WorkspaceID
			}
			target, err := reader.Work(ctx, work, team)
			if err != nil {
				return err
			}
			if target.ID != work || (target.ComponentType != "task" && target.ComponentType != "subtask") {
				return userapi.ErrInvalidRequest
			}
			if workspace != "" && (ref.Kind == contextcli.WorkRefID || target.WorkspaceID != "") && target.WorkspaceID != workspace {
				return userapi.ErrPermission
			}
			if target.WorkspaceID != "" {
				workspace = target.WorkspaceID
			}
			if !dryRun && workspace == "" {
				owner, e := reader.ResolveWorkReference(ctx, userapi.WorkReferenceRequest{Reference: target.KeyNumber, TeamID: team})
				if e != nil {
					return e
				}
				if owner.ID != work || owner.TeamID == nil || *owner.TeamID != team {
					return userapi.ErrInvalidResponse
				}
				workspace = owner.WorkspaceID
			}
		}
		if !dryRun {
			parent, err = client.ReadGrantID()
			if err != nil {
				return err
			}
		}
		result = CommentResult{InputFormat: change.InputFormat, Emoji: change.Emoji, TargetCommentID: change.CommentID, ParentID: change.ParentID, Action: change.Action, AccountID: person.ID, TeamID: team, WorkID: work, Key: key, DryRun: dryRun}
		return nil
	})
	if err != nil {
		return CommentResult{}, err
	}
	if dryRun {
		return result, nil
	}
	err = s.withWriteApproval(ctx, change.Scope(), workspace, parent, func(writer *userauth.Client, grant userauth.Credential) error {
		var err error
		change.ComponentID, change.TeamID, change.ExpectedUserID = work, team, result.AccountID
		change.ParentGrantID, change.WorkspaceID = parent, workspace
		if change.Scope() == userauth.CommentWriteScope {
			change.Receipt = new(userauth.CommentReceipt)
		}
		result.CommentID, err = writer.SubmitComment(ctx, grant, change)
		if err == nil && change.Scope() == userauth.CommentWriteScope {
			if change.Receipt.ID != "" {
				result.CommentReceipt = change.Receipt
				result.StatusCode = change.Receipt.Status
				result.Success, result.ComponentID = true, work
			} else {
				result.CommentDataWarning = "댓글은 저장됐지만 저장 당시의 상태 정보는 확인할 수 없습니다."
			}
		}
		return err
	})
	if err != nil {
		return CommentResult{}, err
	}
	return result, nil
}
