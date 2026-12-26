package userauth

import (
	"context"
	"errors"
	"time"
)

func (m *Manager) AccessToken(ctx context.Context) (string, error) {
	credential, err := m.accessCredential(ctx, "", "")
	return credential.AccessToken, err
}

// The store lock spans reload, network rotation and save. This is required
// across CLI processes, not merely goroutines or Manager instances.
func (m *Manager) accessCredential(ctx context.Context, rejected, expectedSession string) (Credential, error) {
	generation := m.generation.Load()
	unlock, err := m.lock(ctx)
	if err != nil {
		return Credential{}, err
	}
	defer unlock()
	return m.accessCredentialLocked(ctx, rejected, expectedSession, generation)
}

// Caller owns the protected store lock for the entire credential operation.
func (m *Manager) accessCredentialLocked(ctx context.Context, rejected, expectedSession string, generation uint64) (Credential, error) {
	if m.generation.Load() != generation {
		return Credential{}, ErrLoggedOut
	}
	var rejectedSession string
	if rejected == "" {
		if grant, ok := m.cachedAccess(ctx, expectedSession, generation); ok {
			if !grant.Rejected {
				if usage := activeUsage.Load(); usage != nil {
					usage.AccessReused.Store(true)
				}
				return grant.credential(), nil
			}
			rejected, rejectedSession = grant.AccessToken, grant.SessionID
		}
	}
	if fresh, handled, err := m.renewCached(ctx, expectedSession, rejected, generation); handled {
		return fresh, err
	}
	credential, save, err := m.loadForRotationLocked(ctx)
	if err != nil {
		return Credential{}, storageError(err)
	}
	if !m.acceptsBinding(credential) {
		return Credential{}, failure("STORAGE_ERROR")
	}
	if m.generation.Load() != generation {
		return Credential{}, ErrLoggedOut
	}
	if expectedSession != "" && credential.SessionID != expectedSession {
		return Credential{}, ErrLoggedOut
	}
	if credential.SessionID == "" {
		return Credential{}, ErrReauthRequired
	}
	if credential.AccessToken == "" {
		return Credential{}, ErrNotAuthenticated
	}
	mustRefresh := credential.RefreshRecoverySecret != "" || !credential.ExpiresAt.After(time.Now().Add(15*time.Second))
	if rejected != "" && rejected == credential.AccessToken && (rejectedSession == "" || rejectedSession == credential.SessionID) {
		mustRefresh = true
	}
	if !mustRefresh {
		if usage := activeUsage.Load(); usage != nil {
			usage.AccessReused.Store(true)
		}
		m.rememberAccess(ctx, credential)
		return credential, nil
	}
	return m.rotateLocked(ctx, credential, generation, save)
}

// The optional save function belongs to one locked attempt. Never cache it on
// Manager or reuse it after unlocking, including after an ambiguous save.
func (m *Manager) loadForRotationLocked(ctx context.Context) (Credential, func(context.Context, Credential) error, error) {
	if store, ok := m.store.(interface {
		LoadForRotationLocked(context.Context) (Credential, func(context.Context, Credential) error, error)
	}); ok {
		return store.LoadForRotationLocked(ctx)
	}
	c, err := m.store.Load(ctx)
	return c, m.store.Save, err
}

// Called only with this grant's lock held, after checking its identity.
func (m *Manager) rotateLocked(ctx context.Context, credential Credential, generation uint64, save func(context.Context, Credential) error) (Credential, error) {
	if credential.RefreshToken == "" {
		if err := m.store.Delete(ctx); err != nil {
			return Credential{}, storageError(err)
		}
		return Credential{}, ErrReauthRequired
	}
	if credential.RefreshRecoverySecret == "" {
		secret, err := newRefreshRecoverySecret()
		if err != nil {
			return Credential{}, err
		}
		credential.RefreshRecoverySecret = secret
		// A failed/ambiguous preparation save must never send a rotation.
		if err := save(ctx, credential); err != nil {
			return Credential{}, storageError(err)
		}
	}
	fresh, err := m.client.RefreshRecover(ctx, credential.RefreshToken, credential.RefreshRecoverySecret)
	if err != nil {
		if errors.Is(err, ErrReauthRequired) {
			if deleteErr := m.store.Delete(ctx); deleteErr != nil {
				return Credential{}, storageError(deleteErr)
			}
		}
		return Credential{}, err
	}
	if m.generation.Load() != generation {
		// The old session cannot be restored after a local logout or account switch.
		_ = m.client.Revoke(ctx, revocationToken(fresh))
		return Credential{}, ErrLoggedOut
	}
	fresh.SessionID = credential.SessionID
	if credential.Binding != nil {
		binding := *credential.Binding
		fresh.Binding = &binding
	}
	if fresh.Scope != "" && credential.Scope != "" && fresh.Scope != credential.Scope {
		return Credential{}, failure("INVALID_RESPONSE")
	}
	if fresh.Scope == "" {
		fresh.Scope = credential.Scope
	}
	if err := save(ctx, fresh); err != nil {
		// The atomic store contains either the old pending pair or the fresh
		// credential. Both can recover; revoking here would destroy both.
		return Credential{}, storageError(err)
	}
	if usage := activeUsage.Load(); usage != nil {
		usage.Refreshed.Store(true)
	}
	return fresh, nil
}
