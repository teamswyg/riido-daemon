package standalonecli

import (
	"context"
	"errors"
	"time"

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
		// The preparation save clears the access item first. If Windows
		// cancels before storing recovery, keep only an existing denial.
		// Never restore a usable token or repopulate an empty slot.
		var denied userauth.AccessGrant
		// Earlier workspace approvals can be unbound. The comparison below
		// still requires both bindings to match, including absence on both.
		preserveDenial := (scope == "read" && binding != nil) || userauth.IsWriteScope(scope)
		if preserveDenial && next.RefreshRecoverySecret != "" && c.ExpiresAt.After(time.Now()) {
			g, e := s.LoadAccess(ctx)
			if e == nil && g.Rejected && g.SessionID == session && g.Scope == scope && g.AccessToken == c.AccessToken &&
				g.TokenType == c.TokenType && userauth.SameCredentialBinding(binding, g.Binding) {
				denied = g
			}
		}
		err := s.commitCredential(ctx, pending, next)
		if denied.Rejected && errors.Is(err, userauth.ErrConfirmationCancelled) {
			if restoreErr := s.SaveAccess(ctx, denied); restoreErr != nil {
				return errors.Join(err, restoreErr)
			}
		}
		return err
	}
	return c, save, nil
}
