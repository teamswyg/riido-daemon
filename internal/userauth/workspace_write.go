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

// A rejected bearer must not remove a concurrently renewed or replaced credential.
func (m *Manager) ForgetRejectedWrite(ctx context.Context, rejected Credential) error {
	unlock, err := m.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	var current Credential
	if cached, ok := m.cachedAccess(ctx, "", m.generation.Load()); ok {
		current = cached
	} else {
		current, err = m.store.Load(ctx)
		if errors.Is(err, ErrNotAuthenticated) {
			return nil
		}
		if err != nil {
			return storageError(err)
		}
	}
	if current.SessionID != rejected.SessionID || current.AccessToken != rejected.AccessToken {
		return nil
	}
	return m.store.Delete(ctx)
}
