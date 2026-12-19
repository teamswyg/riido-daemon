package userauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type rollingStore struct {
	*cachingStore
	item  Renewal
	saves int
	fail  int
}

func (s *rollingStore) LoadRenewal(context.Context) (Renewal, error) { return s.item, nil }
func (s *rollingStore) SaveRenewal(_ context.Context, r Renewal) error {
	s.saves++
	if s.saves == s.fail {
		return errors.New("fixture failure")
	}
	s.item = r
	return nil
}
func (s *rollingStore) DeleteRenewal(context.Context) error { s.item = Renewal{}; return nil }

func rollingFixture(t *testing.T, scope string, handler http.HandlerFunc) (*Client, *rollingStore) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	cfg := configFor(server)
	cfg.Rolling = true
	cfg.Scopes = []string{scope}
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	c := validCredential()
	c.Scope = scope
	c.sessionToken = "test-seed"
	c.ExpiresAt = time.Now().Add(-time.Hour)
	if scope == "read" {
		c.Binding = &CredentialBinding{Resource: server.URL, ClientID: "riido-cli", AccountID: "verified-account", KeyFingerprint: strings.Repeat("a", 64), AuthOrigin: AuthOriginBrowser}
	}
	r, ok := c.Enrollment(server.URL)
	if !ok {
		t.Fatal("no enrollment")
	}
	g := c.AccessGrant()
	for _, record := range []any{c, g} {
		data, err := json.Marshal(record)
		if err != nil || strings.Contains(string(data), c.sessionToken) {
			t.Fatal("renewal leaked to legacy record")
		}
	}
	c.sessionToken = ""
	return client, &rollingStore{cachingStore: &cachingStore{fakeStore: newFakeStore(c), grant: &g}, item: r}
}

func TestRollingConcurrentAccess(t *testing.T) {
	for _, scope := range append([]string{"read"}, EverydayWriteScopes()...) {
		t.Run(scope, func(t *testing.T) {
			var requests atomic.Int32
			client, store := rollingFixture(t, scope, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != http.MethodPost || r.URL.Path != "/oauth/token" || r.Header.Get("Riido-Cli-Session") != "rolling-v1" || r.FormValue("grant_type") != sessionRenewalGrant || r.FormValue("session_token") != "test-seed" || len(r.FormValue("recovery_secret")) != 43 || r.FormValue("refresh_token") != "" {
					t.Error("bad renewal request")
				}
				fmt.Fprintf(w, `{"session_token":"next","access_token":"new-access","scope":%q,"token_type":"Bearer","expires_in":86400}`, scope)
			})
			var workers sync.WaitGroup
			for range 10 {
				workers.Go(func() {
					token, err := NewManager(client, store).AccessToken(t.Context())
					if err != nil || token != "new-access" {
						t.Error("automatic renewal", err)
					}
				})
			}
			workers.Wait()
			if store.loads != 0 || requests.Load() != 1 || store.saves != 2 || store.item.Pending != "" || store.item.Token != "next" || store.credential.RefreshToken != "old-refresh" {
				t.Fatal("duplicate confirmation, rotation or primary change")
			}
		})
	}
}

func TestRollingLostReplyAndStorageFailure(t *testing.T) {
	for _, failure := range []int{0, 1, 2} {
		t.Run(fmt.Sprint(failure), func(t *testing.T) {
			var calls atomic.Int32
			var nonce string
			client, store := rollingFixture(t, AgentExecuteScope, func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if n == 1 {
					nonce = r.FormValue("recovery_secret")
				} else if nonce != r.FormValue("recovery_secret") {
					t.Error("lost retry pair")
				}
				if n == 1 && failure == 0 {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				fmt.Fprintf(w, `{"session_token":"next","access_token":"fresh","scope":%q,"token_type":"Bearer","expires_in":86400}`, AgentExecuteScope)
			})
			store.fail = failure
			if _, err := NewManager(client, store).AccessToken(t.Context()); err == nil || store.loads != 0 || store.saveCalls != 0 {
				t.Fatal("ambiguous result used or prompted")
			}
			if failure == 1 && calls.Load() != 0 {
				t.Fatal("sent before persisting")
			}
			token, err := NewManager(client, store).AccessToken(t.Context())
			if token != "fresh" || err != nil || store.loads != 0 || store.item.Pending != "" {
				t.Fatal("retry failed", err)
			}
		})
	}
}

func TestRollingRejectsCrossScopeAndLogin(t *testing.T) {
	client, store := rollingFixture(t, WorkWriteScope, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"session_token":"other","access_token":"wrong-scope","scope":"read","token_type":"Bearer","expires_in":86400}`)
	})
	m := NewManager(client, store)
	if _, err := m.accessCredential(t.Context(), "", "different"); !errors.Is(err, ErrLoggedOut) || store.saves != 0 {
		t.Fatal("wrong session")
	}
	if _, err := m.AccessToken(t.Context()); err == nil || store.saveCalls != 0 || store.loads != 0 {
		t.Fatal("wrong scope")
	}
}

func TestRollingServerRollback(t *testing.T) {
	client, store := rollingFixture(t, "read", func(w http.ResponseWriter, r *http.Request) {
		switch r.FormValue("grant_type") {
		case sessionRenewalGrant:
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"unsupported_grant_type"}`)
		case refreshRecoveryGrant:
			if r.FormValue("refresh_token") != "old-refresh" || r.FormValue("session_token") != "" {
				t.Error("lost primary")
			}
			fmt.Fprint(w, `{"access_token":"fallback","refresh_token":"rotated","scope":"read","token_type":"Bearer","expires_in":3600,"refresh_recovery":"v1"}`)
		default:
			t.Error("unexpected endpoint")
		}
	})
	token, err := NewManager(client, store).AccessToken(t.Context())
	if err != nil || token != "fallback" || store.item.Token != "" || store.loads != 1 {
		t.Fatal("legacy fallback", err)
	}
}

type renewalReadFailure struct {
	*rollingStore
	err error
}

func (s *renewalReadFailure) LoadRenewal(context.Context) (Renewal, error) {
	return Renewal{}, s.err
}

func TestRollingReadFailureDoesNotOpenAnotherPrompt(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cause error
	}{
		{"cancelled", ErrConfirmationCancelled},
		{"locked", ErrStoreLocked},
		{"unavailable", errors.New("cannot read credential")},
		{"context", context.Canceled},
		{"missing", ErrNotAuthenticated},
	} {
		for _, source := range []string{"access", "renewal"} {
			t.Run(source+"/"+tc.name, func(t *testing.T) {
				client, store := rollingFixture(t, "read", func(w http.ResponseWriter, _ *http.Request) {
					t.Error("unexpected network request")
					w.WriteHeader(http.StatusBadRequest)
				})
				store.credential.ExpiresAt = time.Now().Add(time.Hour)
				var backend CredentialStore = store
				if source == "access" {
					store.loadErr = tc.cause
				} else {
					backend = &renewalReadFailure{rollingStore: store, err: tc.cause}
				}
				token, err := NewManager(client, backend).AccessToken(t.Context())
				if errors.Is(tc.cause, ErrNotAuthenticated) {
					if err != nil || token != "old-access" || store.loads != 1 {
						t.Fatal("old login unavailable", err)
					}
					return
				}
				if err == nil || token != "" || store.loads != 0 || store.saves != 0 || !store.present || store.item.Token != "test-seed" {
					t.Fatal("read failure prompted, discarded or renewed login")
				}
				if tc.name != "unavailable" && !errors.Is(err, tc.cause) {
					t.Fatal("lost failure reason", err)
				}
			})
		}
	}
}
