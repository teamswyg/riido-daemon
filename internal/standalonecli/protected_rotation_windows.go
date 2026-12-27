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
		// A matching denial is never usable. Keep it through the protected
		// save so a cancelled or interrupted helper cannot lose the denial
		// while the primary record still holds the old bearer.
		checkDenial := (scope == "read" && binding != nil) || userauth.IsWriteScope(scope)
		if checkDenial && next.RefreshRecoverySecret != "" && c.ExpiresAt.After(time.Now()) {
			g, e := s.LoadAccess(ctx)
			if e != nil && !errors.Is(e, userauth.ErrNotAuthenticated) {
				return e
			}
			// Both bindings may be absent for older workspace approvals.
			if e == nil && g.Rejected && g.SessionID == session && g.Scope == scope && g.AccessToken == c.AccessToken &&
				g.TokenType == c.TokenType && userauth.SameCredentialBinding(binding, g.Binding) {
				prepared := protectedSession{SchemaVersion: protectedSessionVersion, Credential: next, PendingLink: pending}
				if err := s.saveRecord(ctx, prepared); err != nil {
					return err
				}
				return s.clearAccess(ctx)
			}
		}
		return s.commitCredential(ctx, pending, next)
	}
	return c, save, nil
}
