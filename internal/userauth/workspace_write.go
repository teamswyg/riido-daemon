package userauth

import (
	"context"
	"crypto/rand"
	"errors"
	"time"
)

// Serialize first consent and refresh across CLI processes using the native slot lock.
func (m *Manager) WorkspaceWriteAccess(ctx context.Context, scope string, authorize func() (Credential, error)) (Credential, error) {
	if !IsWriteScope(scope) || len(m.client.config.Scopes) != 1 || m.client.config.Scopes[0] != scope {
		return Credential{}, failure("INVALID_CONFIG")
	}
	unlock, err := m.lock(ctx)
	if err != nil {
		return Credential{}, err
	}
	defer unlock()
	var grant Credential
	present := true
	if store, ok := m.store.(interface {
		Status(context.Context) (bool, error)
	}); ok {
		present, err = store.Status(ctx)
		if err != nil {
			return Credential{}, storageError(err)
		}
	}
	if present {
		grant, err = m.accessCredentialLocked(ctx, "", "", m.generation.Load())
		if err != nil && !errors.Is(err, ErrNotAuthenticated) && !errors.Is(err, ErrReauthRequired) {
			return Credential{}, err
		}
	}
	reuse := present && err == nil
	if !reuse {
		grant, err = authorize()
		if err != nil {
			return Credential{}, err
		}
		if grant.Scope != scope || grant.TokenType != "Bearer" || grant.RefreshToken == "" || grant.AccessToken == "" || !grant.ExpiresAt.After(time.Now()) {
			return Credential{}, failure("INVALID_RESPONSE")
		}
		grant.SessionID = rand.Text()
		if err = m.store.Save(ctx, grant); err != nil {
			_ = m.client.Revoke(ctx, grant.RefreshToken)
			return Credential{}, storageError(err)
		}
	}
	if grant.Scope != scope || grant.TokenType != "Bearer" || grant.AccessToken == "" {
		return Credential{}, failure("INVALID_RESPONSE")
	}
	if usage := activeUsage.Load(); usage != nil {
		if reuse {
			usage.ApprovalReused.Store(true)
		} else {
			usage.NewApproval.Store(true)
		}
	}
	return grant.AccessGrant().credential(), nil
}

// RejectWorkspaceWrite marks only the bearer that failed. Keep the approval
// until the server checks its refresh grant on the next explicit write.
// No browser, protected read or write replay is needed on a cache hit.
func (m *Manager) RejectWorkspaceWrite(ctx context.Context, rejected Credential) error {
	if rejected.SessionID == "" || rejected.AccessToken == "" || !IsWriteScope(rejected.Scope) ||
		len(m.client.config.Scopes) != 1 || m.client.config.Scopes[0] != rejected.Scope {
		return failure("INVALID_CONFIG")
	}
	unlock, err := m.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	matches := func(c Credential) bool {
		return c.SessionID == rejected.SessionID && c.AccessToken == rejected.AccessToken && c.Scope == rejected.Scope && m.acceptsBinding(c)
	}
	if cache, ok := m.store.(AccessCache); ok {
		if grant, err := cache.LoadAccess(ctx); err == nil {
			if !matches(grant.credential()) || grant.Rejected {
				return nil
			}
			grant.Rejected = true
			if err := cache.SaveAccess(ctx, grant); err != nil {
				return storageError(err)
			}
			return nil
		}
	}
	// Without a cache, expire just the access token. Keep pending recovery
	// under the same lock without reopening the Windows protected record.
	current, save, err := m.loadForRotationLocked(ctx)
	if errors.Is(err, ErrNotAuthenticated) {
		return nil
	}
	if err != nil {
		return storageError(err)
	}
	if !matches(current) || !current.ExpiresAt.After(time.Now()) {
		return nil
	}
	current.ExpiresAt = time.Now()
	if err := save(ctx, current); err != nil {
		return storageError(err)
	}
	return nil
}
