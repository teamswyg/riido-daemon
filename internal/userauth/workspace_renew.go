package userauth

import (
	"context"
	"slices"
	"time"
)

// RenewExpiredWorkspaceAccess is for an already verified interactive write.
// It never offers consent, returns a bearer or uses an access-cache entry as
// authorization. Match the protected record again under the rotation lock.
func (m *Manager) RenewExpiredWorkspaceAccess(ctx context.Context, scope string) error {
	if !slices.Contains(EverydayWriteScopes(), scope) || len(m.client.config.Scopes) != 1 || m.client.config.Scopes[0] != scope {
		return failure("INVALID_CONFIG")
	}
	cache, ok := m.store.(AccessCache)
	if !ok {
		return nil
	}
	generation := m.generation.Load()
	unlock, err := m.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	g, err := cache.LoadAccess(ctx)
	if err != nil || g.Rejected || g.SessionID == "" || g.Scope != scope || g.TokenType != "Bearer" || g.AccessToken == "" || g.ExpiresAt.IsZero() || g.ExpiresAt.After(time.Now().Add(15*time.Second)) || !m.acceptsBinding(g.credential()) {
		return nil
	}
	c, save, err := m.loadForRotationLocked(ctx)
	if err != nil {
		return storageError(err)
	}
	if c.SessionID != g.SessionID || c.Scope != scope || c.TokenType != g.TokenType || c.AccessToken != g.AccessToken || !c.ExpiresAt.Equal(g.ExpiresAt) ||
		!SameCredentialBinding(c.Binding, g.Binding) || c.RefreshToken == "" || c.RefreshRecoverySecret != "" || generation != m.generation.Load() {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err = m.rotateLocked(ctx, c, generation, save)
	return err
}
