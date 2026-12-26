package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// LoadForRotationLocked avoids two extra CNG decryptions in a single Windows
// refresh. The caller holds the slot lock through preparation and commit.
// Both writes still go through the user-presence protected native helper.
func (s *ProtectedStore) LoadForRotationLocked(ctx context.Context) (userauth.Credential, func(context.Context, userauth.Credential) error, error) {
	record, err := s.loadRecord(ctx)
	if err != nil {
		return userauth.Credential{}, nil, err
	}
	c := record.Credential
	session, scope, pending := c.SessionID, c.Scope, record.PendingLink
	var binding *userauth.CredentialBinding
	if c.Binding != nil {
		snapshot := *c.Binding
		binding = &snapshot
	}
	save := func(ctx context.Context, next userauth.Credential) error {
		if session == "" || next.SessionID != session || (scope != "" && next.Scope != scope) ||
			!userauth.SameCredentialBinding(binding, next.Binding) || !s.acceptsCredential(next) {
			return securecredential.ErrUnavailable
		}
		return s.commitCredential(ctx, pending, next)
	}
	return c, save, nil
}
