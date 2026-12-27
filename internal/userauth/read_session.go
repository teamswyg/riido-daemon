package userauth

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
)

// SessionReadClient is valid only inside WithReadSession. Callers supply fixed
// read-only operations and consume/close each response before returning.
type SessionReadClient interface {
	ReadGrantID() (string, error)
	DoRead(context.Context, *http.Request) (*http.Response, error)
	ReadTaskThreads(context.Context, string, string) ([]byte, int, error)
	ReadTaskAgents(context.Context, string, string, string, string, func([]byte, int) error) error
}

// WithReadSession binds a compound read to one protected login.
// DoRead stays same-origin; dedicated readers own their fixed cross-origin hops.
// The cross-process store lock covers all network calls and response parsing.
// Callers must discard their result whenever this method returns an error.
func (m *Manager) WithReadSession(ctx context.Context, read func(SessionReadClient) error) error {
	if read == nil {
		return failure("UNSAFE_REQUEST")
	}
	return m.withReadSession(ctx, func(client SessionReadClient, _ *CredentialBinding) error { return read(client) })
}

// WithLoginSession checks the account bound at sign-in under the same lock as
// the live identity read. Legacy credentials need an interactive login.
func (m *Manager) WithLoginSession(ctx context.Context, origin string, verify func(SessionReadClient, string) error) error {
	if verify == nil {
		return failure("UNSAFE_REQUEST")
	}
	return m.withReadSession(ctx, func(client SessionReadClient, binding *CredentialBinding) error {
		if binding == nil {
			return ErrReauthRequired
		}
		if binding.AuthOrigin != origin {
			return failure("STORAGE_ERROR")
		}
		return verify(client, binding.AccountID)
	})
}

func (m *Manager) withReadSession(ctx context.Context, read func(SessionReadClient, *CredentialBinding) error) error {
	generation := m.generation.Load()
	unlock, err := m.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	credential, err := m.accessCredentialLocked(ctx, "", "", generation)
	if err != nil {
		return err
	}
	session := &sessionReadClient{manager: m, generation: generation, sessionID: credential.SessionID, grantID: readGrantLocator(credential.AccessToken), active: true}
	defer session.close()
	if err := read(session, credential.Binding); err != nil {
		return err
	}
	return session.checkLogin(ctx)
}

type sessionReadClient struct {
	mu         sync.Mutex
	manager    *Manager
	sessionID  string
	grantID    string
	generation uint64
	active     bool
}

// The caller holds the cross-process store lock for this session.
func (s *sessionReadClient) checkLogin(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m := s.manager
	if !s.active || m.generation.Load() != s.generation {
		return ErrLoggedOut
	}
	// The store keeps the access cache in step with Save and Delete, so a
	// cached session answers without another user-presence prompt (RIID-6014).
	if session, ok := m.cachedSession(ctx); ok {
		if session != s.sessionID || m.generation.Load() != s.generation {
			return ErrLoggedOut
		}
		return nil
	}
	current, err := m.store.Load(ctx)
	if err != nil {
		return storageError(err)
	}
	if current.SessionID != s.sessionID || m.generation.Load() != s.generation {
		return ErrLoggedOut
	}
	return nil
}

func (s *sessionReadClient) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active = false
}

func (s *sessionReadClient) DoRead(ctx context.Context, request *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.manager
	if !s.active || m.generation.Load() != s.generation {
		return nil, ErrLoggedOut
	}
	if request == nil || !m.client.permits(request.URL) || request.Host != "" && !strings.EqualFold(request.Host, request.URL.Host) {
		return nil, failure("UNSAFE_REQUEST")
	}
	if request.Method != http.MethodGet && request.Method != http.MethodHead && (request.Method != http.MethodPost || request.Body == nil || request.GetBody == nil) {
		return nil, failure("UNSAFE_REQUEST")
	}
	credential, err := m.accessCredentialLocked(ctx, "", s.sessionID, s.generation)
	if err != nil {
		return nil, err
	}
	response, err := s.send(ctx, request, credential, false)
	if err == nil && request.Method == http.MethodPost {
		retry, err := waitForReadRetry(ctx, response)
		if err != nil {
			return nil, err
		}
		if retry {
			credential, err = m.accessCredentialLocked(ctx, "", s.sessionID, s.generation)
			if err != nil {
				return nil, err
			}
			return s.send(ctx, request, credential, true)
		}
	}
	if err != nil || response.StatusCode != http.StatusUnauthorized {
		return response, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	_ = response.Body.Close()
	credential, err = m.accessCredentialLocked(ctx, credential.AccessToken, s.sessionID, s.generation)
	if err != nil {
		return nil, err
	}
	return s.send(ctx, request, credential, true)
}

func (s *sessionReadClient) send(ctx context.Context, request *http.Request, sent Credential, retry bool) (*http.Response, error) {
	response, err := s.manager.send(ctx, request, sent.AccessToken, retry)
	if s.manager.generation.Load() != s.generation {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		return nil, ErrLoggedOut
	}
	if err == nil && response.StatusCode == http.StatusUnauthorized && s.manager.boundWindowsRead(sent) {
		if markErr := s.manager.markReadDeniedLocked(ctx, sent); markErr != nil {
			_ = response.Body.Close()
			return nil, markErr
		}
	}
	return response, err
}
