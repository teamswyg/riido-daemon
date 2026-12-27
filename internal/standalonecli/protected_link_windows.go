package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// The session and pending request share one protected Windows record. Read
// them once under the same lock, without carrying the credential into polling.
func (s *ProtectedStore) linkSnapshot(ctx context.Context) (string, *PendingLink, error) {
	if s == nil || !validLinkResource(s.Resource) {
		return "", nil, securecredential.ErrUnavailable
	}
	unlock, err := s.Lock(ctx)
	if err != nil {
		return "", nil, err
	}
	defer unlock()
	record, err := s.loadRecord(ctx)
	if err != nil {
		return "", nil, err
	}
	id := record.Credential.SessionID
	if !linkBindingID(id) {
		return "", nil, userauth.ErrNotAuthenticated
	}
	return id, record.PendingLink, nil
}
