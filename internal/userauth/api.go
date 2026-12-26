package userauth

import (
	"context"
	"io"
	"net/http"
	"runtime"
	"strings"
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
			credential, err = m.accessCredential(ctx, "", credential.SessionID)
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
	credential, err = m.afterReadRejection(ctx, credential)
	if err != nil {
		return nil, err
	}
	return m.send(ctx, request, credential.AccessToken, true)
}

// Concurrent reads release the grant lock during HTTP. On Windows, another
// process may have already rotated this login by the time a late 401 arrives.
// Recheck only the bound short-lived read grant under the same rotation lock.
func (m *Manager) afterReadRejection(ctx context.Context, old Credential) (Credential, error) {
	if runtime.GOOS != "windows" || old.SessionID == "" || old.Binding == nil || old.Scope != "read" ||
		old.TokenType != "Bearer" || len(m.client.config.Scopes) != 1 || m.client.config.Scopes[0] != "read" {
		return m.accessCredential(ctx, old.AccessToken, old.SessionID)
	}
	generation := m.generation.Load()
	unlock, err := m.lock(ctx)
	if err != nil {
		return Credential{}, err
	}
	defer unlock()
	if g, ok := m.cachedAccess(ctx, "", generation); ok {
		if g.SessionID != old.SessionID || !SameCredentialBinding(old.Binding, g.Binding) {
			return Credential{}, ErrLoggedOut
		}
		if g.AccessToken != old.AccessToken && g.Rejected {
			return Credential{}, ErrReauthRequired
		}
		if g.AccessToken != old.AccessToken && g.Scope == old.Scope && g.TokenType == "Bearer" {
			if usage := activeUsage.Load(); usage != nil {
				usage.AccessReused.Store(true)
			}
			return g.credential(), nil
		}
	}
	return m.accessCredentialLocked(ctx, old.AccessToken, old.SessionID, generation)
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
