package standalonecli

import (
	"context"
	"errors"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// LogoutIfAbsentLocked clears only the selected origin's orphaned DPAPI
// item. Existing credentials still take the full protected revocation path.
// The caller holds the same lock used by login and pending repair changes.
func (s *ProtectedStore) LogoutIfAbsentLocked(ctx context.Context) (bool, error) {
	present, err := s.Native.Status(ctx)
	if err != nil && !errors.Is(err, securecredential.ErrNotFound) {
		return false, mapStorageError(err)
	}
	if present {
		return false, nil
	}
	// Never send a protected delete in a noninteractive session just to
	// discover that the repair item was also absent. A real pending repair
	// still needs explicit confirmation, even if the login is already gone.
	if repair, ok := s.RepairNative.(*securecredential.Store); ok && !repair.Interactive {
		pending, err := repair.Status(ctx)
		if err != nil {
			return false, mapStorageError(err)
		}
		if pending {
			return false, mapStorageError(securecredential.ErrInteractionRequired)
		}
	} else if err := s.ClearLocalRequestsOnLogout(ctx); err != nil {
		return false, err
	}
	if err := s.clearAccess(ctx); err != nil {
		return true, err
	}
	if userauth.RollingClient() {
		return true, s.DeleteRenewal(ctx)
	}
	return true, nil
}
