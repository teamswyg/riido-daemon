package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) ChangeWorkMaterial(ctx context.Context, q userauth.WorkMaterial, ref userapi.WorkReferenceRequest, file *userauth.MaterialUpload) (string, error) {
	err := s.manager.WithReadSession(ctx, func(client userauth.SessionReadClient) error {
		reader := userapi.Reader{Endpoint: s.origin + "/graphql", Client: client}
		person, err := reader.Whoami(ctx)
		if err != nil {
			return err
		}
		source, err := resolveWorkChangeTarget(ctx, reader, ref, q.WorkspaceID, q.TeamID, true)
		if err != nil {
			return err
		}
		q.ComponentID, q.ExpectedUpdatedAt = source.ID, source.UpdatedAt
		q.ExpectedUserID = person.ID
		q.ParentGrantID, err = client.ReadGrantID()
		return err
	})
	if err != nil {
		return "", err
	}
	var saved string
	err = s.withWriteApproval(ctx, userauth.WorkMaterialsScope, q.WorkspaceID, q.ParentGrantID, func(client *userauth.Client, grant userauth.Credential) error {
		var err error
		saved, err = client.SubmitWorkMaterial(ctx, grant, q, file)
		return err
	})
	return saved, err
}
