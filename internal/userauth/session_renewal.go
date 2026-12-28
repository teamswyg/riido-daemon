package userauth

import (
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"slices"
	"time"
)

const sessionRenewalGrant = "urn:riido:params:oauth:grant-type:session-renewal"

// Set only by the release build that ships the signed, caller-verifying
// helper. An older server ignores negotiation and returns no enrollment.
var rollingClient string

func RollingClient() bool { return rollingClient == "mac-v1" || windowsRenewalPreview }

type Renewal struct {
	Version   int                `json:"version"`
	SessionID string             `json:"session_id"`
	Binding   *CredentialBinding `json:"binding,omitempty"`
	Resource  string             `json:"resource"`
	Scope     string             `json:"scope"`
	Token     string             `json:"token"`
	Pending   string             `json:"pending,omitempty"`
}

func (Renewal) String() string   { return "[redacted renewal]" }
func (Renewal) GoString() string { return "[redacted renewal]" }

type RenewalStore interface {
	AccessCache
	LoadRenewal(context.Context) (Renewal, error)
	SaveRenewal(context.Context, Renewal) error
	DeleteRenewal(context.Context) error
}

func everyday(scope string) bool {
	return scope == "read" || slices.Contains(EverydayWriteScopes(), scope)
}

// Write a new enrollment only after the protected login commit. The seed
// never enters either the v4 record or the access grant. A missing seed
// simply leaves the previous-version path available.
func (c Credential) Enrollment(resource string) (Renewal, bool) {
	if c.SessionID == "" || c.sessionToken == "" || len(c.sessionToken) > 512 || c.RefreshRecoverySecret != "" || c.RefreshToken == "" || c.sessionToken == c.RefreshToken || c.sessionToken == c.AccessToken || !everyday(c.Scope) || resource == "" {
		return Renewal{}, false
	}
	if c.Scope == "read" && c.Binding == nil {
		return Renewal{}, false
	}
	return Renewal{Version: 1, SessionID: c.SessionID, Binding: c.Binding, Resource: resource, Scope: c.Scope, Token: c.sessionToken}, true
}

// Caller holds the ordinary cross-process grant lock. Never start authorization
// or retry a mutation here. On network or storage ambiguity leave the same
// pending pair in custody; on server rollback let the primary login take over.
func (m *Manager) renewCached(ctx context.Context, expected, rejected string, generation uint64) (Credential, bool, error) {
	store, ok := m.store.(RenewalStore)
	if !ok || !m.client.config.Rolling || len(m.client.config.Scopes) != 1 {
		return Credential{}, false, nil
	}
	cached, err := store.LoadAccess(ctx)
	if errors.Is(err, ErrNotAuthenticated) {
		return Credential{}, false, nil
	}
	if err != nil {
		return Credential{}, true, storageError(err)
	}
	if cached.Scope != m.client.config.Scopes[0] || !everyday(cached.Scope) || cached.SessionID == "" || cached.AccessToken == "" || cached.TokenType != "Bearer" || !m.acceptsBinding(cached.credential()) || cached.Scope == "read" && cached.Binding == nil {
		return Credential{}, false, nil
	}
	if expected != "" && cached.SessionID != expected {
		return Credential{}, true, ErrLoggedOut
	}
	if !cached.Rejected && cached.AccessToken != rejected && cached.ExpiresAt.After(time.Now().Add(15*time.Second)) {
		return cached.credential(), true, nil
	}
	r, err := store.LoadRenewal(ctx)
	if errors.Is(err, ErrNotAuthenticated) {
		return Credential{}, false, nil
	}
	if err != nil {
		return Credential{}, true, storageError(err)
	}
	if r.Version != 1 || r.SessionID != cached.SessionID || r.Resource != m.client.config.Resource || r.Scope != cached.Scope || !SameCredentialBinding(cached.Binding, r.Binding) || r.Token == "" || len(r.Token) > 512 {
		return Credential{}, false, nil
	}
	if r.Pending == "" {
		r.Pending, err = newRefreshRecoverySecret()
		if err != nil {
			return Credential{}, true, err
		}
		if err = store.SaveRenewal(ctx, r); err != nil {
			return Credential{}, true, storageError(err)
		}
	}
	if m.generation.Load() != generation {
		return Credential{}, true, ErrLoggedOut
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(r.Pending)
	if err != nil || len(raw) != 32 || len(r.Pending) != 43 {
		return Credential{}, true, failure("STORAGE_ERROR")
	}
	var result tokenResponse
	form := url.Values{"grant_type": {sessionRenewalGrant}, "session_token": {r.Token}, "recovery_secret": {r.Pending}}
	if err = m.client.formRequest(ctx, m.client.config.Endpoints.TokenURL, form, &result); err != nil {
		if errors.Is(err, ErrReauthRequired) || errors.Is(err, errUnsupportedSession) {
			if err = store.DeleteRenewal(ctx); err != nil {
				return Credential{}, true, storageError(err)
			}
			return Credential{}, false, nil
		}
		return Credential{}, true, err
	}
	fresh, err := credentialFromToken(result)
	if err != nil || fresh.Scope != cached.Scope || result.ExpiresIn > 86400 || result.SessionToken == "" || len(result.SessionToken) > 512 || result.SessionToken == r.Token || result.SessionToken == fresh.AccessToken || fresh.RefreshToken != "" || result.AuthOrigin != "" {
		return Credential{}, true, failure("INVALID_RESPONSE")
	}
	if m.generation.Load() != generation {
		return Credential{}, true, ErrLoggedOut
	}
	fresh.SessionID, fresh.Binding = cached.SessionID, cached.Binding
	r.Token, r.Pending = result.SessionToken, ""
	if err = store.SaveRenewal(ctx, r); err != nil {
		return Credential{}, true, storageError(err)
	}
	if err = store.SaveAccess(ctx, fresh.AccessGrant()); err != nil {
		return Credential{}, true, storageError(err)
	}
	if usage := activeUsage.Load(); usage != nil {
		usage.Refreshed.Store(true)
	}
	return fresh.AccessGrant().credential(), true, nil
}

var errUnsupportedSession = errors.New("unsupported session renewal")
