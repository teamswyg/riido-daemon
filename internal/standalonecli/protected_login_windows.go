package standalonecli

import (
	"context"
	"errors"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// PrepareLoginLocked reads the old grant once for revocation. An empty slot
// returns ErrNotAuthenticated with a usable commit for the first login.
// Only a new session may replace the record and discard its pending link.
func (s *ProtectedStore) PrepareLoginLocked(ctx context.Context, next userauth.Credential) (userauth.Credential, func() error, error) {
	previous, err := s.Load(ctx)
	if err != nil && !errors.Is(err, userauth.ErrNotAuthenticated) {
		return userauth.Credential{}, nil, err
	}
	if next.SessionID == "" || next.SessionID == previous.SessionID || !s.acceptsCredential(next) {
		return userauth.Credential{}, nil, securecredential.ErrUnavailable
	}
	commit := func() error {
		if e := ctx.Err(); e != nil {
			return e
		}
		return s.commitCredential(ctx, nil, next)
	}
	return previous, commit, err
}
