package userauth

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"
)

// Login commits the new session before retiring the old grant. A partial
// cleanup error means the new session remains valid and must not be revoked.
func (m *Manager) Login(ctx context.Context, credential Credential) error {
	if credential.AccessToken == "" || !strings.EqualFold(credential.TokenType, "Bearer") || !credential.ExpiresAt.After(time.Now()) || !m.acceptsBinding(credential) {
		return failure("INVALID_RESPONSE")
	}
	generation := m.generation.Add(1)
	// A deliberate login creates a new identity even if a provider reuses tokens.
	credential.SessionID = rand.Text()
	credential.RefreshRecoverySecret = ""
	unlock, err := m.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	previous, commit, loadErr := m.prepareLoginLocked(ctx, credential)
	if loadErr != nil && !errors.Is(loadErr, ErrNotAuthenticated) {
		return storageError(loadErr)
	}
	if commit == nil || (loadErr == nil && !m.acceptsBinding(previous)) {
		return failure("STORAGE_ERROR")
	}
	if m.generation.Load() != generation {
		return ErrLoggedOut
	}
	if err := commit(); err != nil {
		return storageError(err)
	}
	if usage := activeUsage.Load(); usage != nil {
		usage.Login.Store(true)
		if loadErr == nil {
			usage.Reauthenticated.Store(true)
		}
	}
	if loadErr == nil && !sharesToken(previous, credential) {
		if err := m.client.Revoke(ctx, revocationToken(previous)); err != nil {
			return ErrPreviousGrantRevocationFailed
		}
	}
	return nil
}

func sharesToken(previous, next Credential) bool {
	return previous.AccessToken != "" && previous.AccessToken == next.AccessToken || previous.RefreshToken != "" && previous.RefreshToken == next.RefreshToken
}

// The commit belongs to this login attempt and may only run under its lock.
// A missing prior credential is normal on the first login.
func (m *Manager) prepareLoginLocked(ctx context.Context, next Credential) (Credential, func() error, error) {
	if store, ok := m.store.(interface {
		PrepareLoginLocked(context.Context, Credential) (Credential, func() error, error)
	}); ok {
		return store.PrepareLoginLocked(ctx, next)
	}
	previous, err := m.store.Load(ctx)
	return previous, func() error { return m.store.Save(ctx, next) }, err
}
