package standalonecli

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type renewalSlots interface {
	currentRenewalSlots(ctx context.Context) writeSlots
}

// Bind every copied slot to this command's existing protected session. Older
// helpers can close at their request limit. Never replace them mid-renewal.
func (s *ProtectedStore) currentRenewalSlots(ctx context.Context) writeSlots {
	native, ok := s.Native.(*securecredential.Store)
	if !ok {
		return nil
	}
	bound := native.CurrentSession(ctx)
	if bound == nil {
		return nil
	}
	return &ProtectedStore{Native: bound, Resource: s.Resource, AuthOrigin: s.authOrigin()}
}

// The requested mutation has already succeeded. No sibling failure may cause
// a retry or change that result. Only one scope lock is held at a time.
func (s *Service) renewWorkspacePeers(ctx context.Context, slots writeSlots, workspace, parent, used string) {
	source, ok := slots.(renewalSlots)
	if !ok || workspace == "" || parent == "" || !slices.Contains(userauth.EverydayWriteScopes(), used) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	current := source.currentRenewalSlots(ctx)
	if current == nil {
		return
	}
	for _, scope := range userauth.EverydayWriteScopes() {
		if ctx.Err() != nil {
			return
		}
		if scope == used {
			continue
		}
		slot, err := current.workspaceWriteStore(workspace, parent, scope)
		if err != nil {
			return
		}
		writer, err := s.workspaceWriter(scope)
		if err != nil {
			return
		}
		err = userauth.NewManager(writer, slot).RenewExpiredWorkspaceAccess(ctx, scope)
		if err != nil && !errors.Is(err, userauth.ErrReauthRequired) && !errors.Is(err, userauth.ErrNotAuthenticated) {
			return
		}
	}
}
