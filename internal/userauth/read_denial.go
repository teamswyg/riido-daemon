package userauth

import (
	"context"
	"errors"
	"net/http"
	"runtime"
)

func (m *Manager) boundWindowsRead(c Credential) bool {
	return runtime.GOOS == "windows" && c.Binding != nil && c.SessionID != "" && c.Scope == "read" && c.TokenType == "Bearer" &&
		len(m.client.config.Scopes) == 1 && m.client.config.Scopes[0] == "read"
}

// The caller holds the grant lock. Never replace an access item installed
// while the request was in flight, or reopen a protected login for this flag.
func rejectCachedRead(ctx context.Context, cache AccessCache, g AccessGrant, sent Credential) error {
	if g.Rejected || g.AccessToken != sent.AccessToken || g.SessionID != sent.SessionID ||
		g.Scope != sent.Scope || g.TokenType != sent.TokenType || !SameCredentialBinding(g.Binding, sent.Binding) {
		return nil
	}
	g.Rejected = true
	if err := cache.SaveAccess(ctx, g); err != nil {
		return storageError(err)
	}
	return nil
}

func (m *Manager) markReadDeniedLocked(ctx context.Context, sent Credential) error {
	cache, ok := m.store.(AccessCache)
	if !ok {
		return nil
	}
	g, err := cache.LoadAccess(ctx)
	if errors.Is(err, ErrNotAuthenticated) {
		return nil
	}
	if err != nil {
		return storageError(err)
	}
	return rejectCachedRead(ctx, cache, g, sent)
}

// The first individual 401 is handled under the rotation lock. The final
// response must not start another retry or another confirmation.
func (m *Manager) retryRead(ctx context.Context, request *http.Request, sent Credential) (*http.Response, error) {
	res, err := m.send(ctx, request, sent.AccessToken, true)
	if err != nil || res.StatusCode != http.StatusUnauthorized || !m.boundWindowsRead(sent) {
		return res, err
	}
	unlock, err := m.lock(ctx)
	if err == nil {
		defer unlock()
		err = m.markReadDeniedLocked(ctx, sent)
	}
	if err != nil {
		_ = res.Body.Close()
		return nil, err
	}
	return res, nil
}
