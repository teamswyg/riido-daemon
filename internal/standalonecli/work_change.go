package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) CreateWork(ctx context.Context, workspace, team, key string, fields userauth.WorkFields) (string, error) {
	change := userauth.WorkChange{WorkFields: fields, Action: "CREATE", WorkspaceID: workspace, TeamID: team, Key: key}
	err := s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		reader := userapi.Reader{Endpoint: s.origin + "/graphql", Client: client}
		person, err := reader.Whoami(ctx)
		if err != nil {
			return err
		}
		change.ExpectedUserID = person.ID
		change.ParentGrantID, err = client.ReadGrantID()
		return err
	})
	if err != nil {
		return "", err
	}
	var savedID string
	err = s.withWriteApproval(ctx, userauth.WorkWriteScope, workspace, change.ParentGrantID, func(writer *userauth.Client, grant userauth.Credential) error {
		var e error
		savedID, e = writer.SubmitWorkChange(ctx, grant, change)
		return e
	})
	return savedID, err
}
