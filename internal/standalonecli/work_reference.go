package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// readWorkReference preserves the existing opaque-ID route. Only keys and URLs add a
// lookup. Compound readers hold the same session even when given an ID.
func readWorkReference[T any](ctx context.Context, s *Service, id, team string, workspace []string, compound bool, read func(userapi.Reader, string, string) (T, error)) (T, error) {
	var empty T
	if len(workspace) > 1 {
		return empty, userapi.ErrInvalidRequest
	}
	ref, parseErr := contextcli.ParseWorkRef(id)
	isKey := parseErr == nil && ref.Kind == contextcli.WorkRefKey
	lookup := isKey || s.workURL != nil
	if compound && !lookup && (id == "" || team == "") {
		return empty, userapi.ErrInvalidResponse
	}
	if !lookup && !compound {
		return read(s.reader, id, team)
	}
	q := userapi.WorkReferenceRequest{Reference: ref.Value, TeamID: team}
	if len(workspace) == 1 {
		q.WorkspaceID = workspace[0]
	}
	s.applyWorkURL(&q, id)
	if lookup && !q.Valid() {
		return empty, userapi.ErrInvalidRequest
	}
	var result T
	err := s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		reader := userapi.Reader{Endpoint: s.reader.Endpoint, Client: client}
		if lookup {
			target, err := reader.ResolveWorkReference(ctx, q)
			if err != nil {
				return err
			}
			if target.TeamID == nil {
				return userapi.ErrInvalidRequest
			}
			id, team = target.ID, *target.TeamID
		}
		var err error
		result, err = read(reader, id, team)
		return err
	})
	if err != nil {
		return empty, err
	}
	return result, nil
}
