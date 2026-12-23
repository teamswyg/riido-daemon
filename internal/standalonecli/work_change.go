package standalonecli

import (
	"context"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) ChangeWork(ctx context.Context, action, workspace, team, key string, targetRef, parentRef userapi.WorkReferenceRequest, fields userauth.WorkFields) (string, error) {
	// Only the caller knows which version the draft was based on. A fresh
	// read here would silently accept concurrent edits. The server compares
	// this value under its write lock after checking for an identical replay.
	if action == "UPDATE" && fields.Description != nil {
		if !userauth.ValidWorkRevision(fields.ExpectedBodyRevision) {
			return "", userapi.ErrInvalidRequest
		}
	} else if fields.ExpectedBodyRevision != "" {
		return "", userapi.ErrInvalidRequest
	}
	change := userauth.WorkChange{WorkFields: fields, Action: action, WorkspaceID: workspace, TeamID: team, Key: key}
	err := s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		reader := userapi.Reader{Endpoint: s.origin + "/graphql", Client: client}
		person, err := reader.Whoami(ctx)
		if err != nil {
			return err
		}

		if action != "CREATE" {
			// Templates use the same scoped revision checks for edits and lifecycle changes.
			// The server only considers a template on an exact ID, never on a work key.
			targetRef.IncludeTaskTemplate = action == "UPDATE" || action == "ARCHIVE" || action == "RESTORE" || action == "TRASH"
			target, err := resolveWorkChangeTarget(ctx, reader, targetRef, workspace, team, true)
			if err != nil {
				return err
			}
			change.ComponentID, change.ExpectedUpdatedAt = target.ID, target.UpdatedAt
		}
		if err := resolveWorkSelections(ctx, reader, workspace, team, &change.WorkFields); err != nil {
			return err
		}
		if parentRef.Reference != "" {
			item, err := resolveWorkChangeTarget(ctx, reader, parentRef, workspace, team, false)
			if err != nil {
				return err
			}
			if item.ID == change.ComponentID {
				return userapi.ErrInvalidRequest
			}
			change.ParentTaskID = &item.ID
		}
		change.ExpectedUserID = person.ID
		change.ParentGrantID, err = client.ReadGrantID()
		return err
	})
	if err != nil {
		return "", err
	}
	// Collect approvals separately. Never nest write-slot locks or send a
	// mutation until the last required scope has been approved.
	scopes := change.Scopes()
	var additional []userauth.Credential
	for _, scope := range scopes[1:] {
		if err := s.withWriteApproval(ctx, scope, workspace, change.ParentGrantID, func(_ *userauth.Client, g userauth.Credential) error {
			additional = append(additional, g)
			return nil
		}); err != nil {
			return "", err
		}
	}
	var savedID string
	err = s.withWriteApproval(ctx, scopes[0], workspace, change.ParentGrantID, func(writer *userauth.Client, grant userauth.Credential) error {
		var e error
		savedID, e = writer.SubmitWorkChange(ctx, grant, change, additional...)
		return e
	})
	return savedID, err
}

func resolveWorkChangeTarget(ctx context.Context, reader userapi.Reader, ref userapi.WorkReferenceRequest, workspace, team string, version bool) (userapi.ResolvedWorkReference, error) {
	ref.WorkspaceID, ref.TeamID, ref.LocatorVersion, ref.IncludeVersion = workspace, team, 2, version
	item, err := reader.ResolveWorkReference(ctx, ref)
	if err != nil {
		return item, err
	}
	if item.TeamID == nil || *item.TeamID != team || item.ComponentType != "task" && item.ComponentType != "subtask" {
		return userapi.ResolvedWorkReference{}, userapi.ErrInvalidRequest
	}
	if version {
		if _, err = time.Parse(time.RFC3339Nano, item.UpdatedAt); err != nil {
			return userapi.ResolvedWorkReference{}, userapi.ErrInvalidResponse
		}
	}
	return item, nil
}
