package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) DocumentBody(ctx context.Context, team, kind, id string, representation ...string) (userapi.DocumentBody, error) {
	return s.reader.DocumentBody(ctx, team, kind, id, representation...)
}

func (s *Service) DocumentHistory(ctx context.Context, q userapi.DocumentHistoryRequest) (userapi.DocumentHistoryPage, error) {
	return s.reader.DocumentHistory(ctx, q)
}

func (s *Service) ChangeDocument(ctx context.Context, q userauth.DocumentChange) (string, error) {
	if err := s.workspaceWriteActor(ctx, &q.ExpectedUserID, &q.ParentGrantID); err != nil {
		return "", err
	}
	var id string
	err := s.withWriteApproval(ctx, q.Scope(), q.WorkspaceID, q.ParentGrantID, func(c *userauth.Client, g userauth.Credential) error {
		var err error
		id, err = c.ChangeDocument(ctx, g, q)
		return err
	})
	return id, err
}

// Central components have no owning team. The document provider still
// requires a readable team in the resolved workspace as a routing hint.
func (s *Service) WorkspaceDocumentBody(ctx context.Context, workspace, id, representation string) (userapi.DocumentBody, error) {
	var empty userapi.DocumentBody
	q := userapi.WorkReferenceRequest{WorkspaceID: workspace, Reference: id, LocatorVersion: 2, IncludeTaskTemplate: true}
	return readWorkspaceLocator(ctx, s, q, func(r userapi.Reader, target userapi.WorkLocator) (userapi.DocumentBody, error) {
		if target.WorkspaceID != workspace || target.ID != id || (target.ComponentType != "project" && target.ComponentType != "milestone") {
			return empty, userapi.ErrInvalidRequest
		}
		teams, err := r.WorkOptions(ctx, userapi.WorkOptionsRequest{WorkspaceID: workspace, Kind: "teams", Page: 1, Limit: 1})
		if err != nil {
			return empty, err
		}
		if teams == nil || teams.WorkspaceID != workspace || len(teams.Items) == 0 || !userapi.ValidThreadReadID(teams.Items[0].ID) {
			return empty, userapi.ErrInvalidRequest
		}
		return r.DocumentBody(ctx, teams.Items[0].ID, "component", id, representation)
	})
}
