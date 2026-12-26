package userauth

import (
	"context"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"
)

// Do adds a user token only to the configured API origin. Only GET/HEAD are
// retried after 401; replay safety of writes or GraphQL POST is not inferred.
func (m *Manager) Do(ctx context.Context, request *http.Request) (*http.Response, error) {
	return m.do(ctx, request, false)
}

func (m *Manager) do(ctx context.Context, request *http.Request, readPOST bool) (*http.Response, error) {
	if m.client == nil || request == nil || !m.client.permits(request.URL) || request.Host != "" && !strings.EqualFold(request.Host, request.URL.Host) {
		return nil, failure("UNSAFE_REQUEST")
	}
	credential, err := m.accessCredential(ctx, "", "")
	if err != nil {
		return nil, err
	}
	response, err := m.send(ctx, request, credential.AccessToken, false)
	if err != nil {
		return nil, err
	}
	if readPOST {
		retry, err := waitForReadRetry(ctx, response)
		if err != nil {
			return nil, err
		}
		if retry {
			credential, err = m.readRetryCredential(ctx, credential, "")
			if err != nil {
				return nil, err
			}
			return m.send(ctx, request, credential.AccessToken, true)
		}
	}
	if response.StatusCode != http.StatusUnauthorized || (request.Method != http.MethodGet && request.Method != http.MethodHead && !readPOST) {
		return response, nil
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	_ = response.Body.Close()
	credential, err = m.readRetryCredential(ctx, credential, credential.AccessToken)
	if err != nil {
		return nil, err
	}
	return m.send(ctx, request, credential.AccessToken, true)
}

// Concurrent reads release the grant lock during HTTP. On Windows, another
// process may have rotated or replaced this login before a read retry.
// Recheck only the bound short-lived read grant under the same rotation lock.
func (m *Manager) readRetryCredential(ctx context.Context, old Credential, rejected string) (Credential, error) {
	if runtime.GOOS != "windows" || old.SessionID == "" || old.Binding == nil || old.Scope != "read" ||
		old.TokenType != "Bearer" || len(m.client.config.Scopes) != 1 || m.client.config.Scopes[0] != "read" {
		return m.accessCredential(ctx, rejected, old.SessionID)
	}
	generation := m.generation.Load()
	unlock, err := m.lock(ctx)
	if err != nil {
		return Credential{}, err
	}
	defer unlock()
	if m.generation.Load() != generation {
		return Credential{}, ErrLoggedOut
	}
	if cache, ok := m.store.(AccessCache); ok {
		// Even an expired replacement can tell us to stop. Checking expiry
		// first would reopen another login just to discover the switch.
		g, err := cache.LoadAccess(ctx)
		if err == nil {
			if m.generation.Load() != generation || g.SessionID != old.SessionID ||
				!SameCredentialBinding(old.Binding, g.Binding) || g.Scope != old.Scope || g.TokenType != old.TokenType {
				return Credential{}, ErrLoggedOut
			}
			if g.Rejected && g.AccessToken != old.AccessToken {
				return Credential{}, ErrReauthRequired
			}
			if !g.Rejected && g.AccessToken != "" && g.AccessToken != rejected && g.ExpiresAt.After(time.Now().Add(15*time.Second)) {
				if usage := activeUsage.Load(); usage != nil {
					usage.AccessReused.Store(true)
				}
				return g.credential(), nil
			}
		}
	}
	fresh, err := m.accessCredentialLocked(ctx, rejected, old.SessionID, generation)
	if err == nil && (!SameCredentialBinding(old.Binding, fresh.Binding) || fresh.Scope != old.Scope || fresh.TokenType != old.TokenType) {
		return Credential{}, ErrLoggedOut
	}
	return fresh, err
}

func (m *Manager) send(ctx context.Context, request *http.Request, token string, retry bool) (*http.Response, error) {
	outbound := request.Clone(ctx)
	if retry && request.Body != nil && request.Body != http.NoBody {
		if request.GetBody == nil {
			return nil, failure("UNSAFE_REQUEST")
		}
		body, err := request.GetBody()
		if err != nil {
			return nil, failure("UNSAFE_REQUEST")
		}
		outbound.Body = body
	}
	outbound.Header.Set("Authorization", "Bearer "+token)
	response, err := m.client.http.Do(outbound)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &Error{Code: "HTTP_ERROR", Retryable: true}
	}
	return response, nil
}
