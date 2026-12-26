package userauth

import (
	"context"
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

// Hold all the old reads until they have left the grant lock. This forces a
// wave of 401s, including replies received after the first successful refresh.
func TestWindowsConcurrentRead401(t *testing.T) {
	const workers = 8
	var old, fresh, rotations atomic.Int32
	ready := make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/oauth/token" && r.FormValue("refresh_token") == "old-refresh":
			rotations.Add(1)
			fmt.Fprint(w, `{"access_token":"new-access","refresh_token":"new-refresh","token_type":"Bearer","expires_in":3600,"refresh_recovery":"v1"}`)
		case r.URL.Path == "/graphql" && r.Header.Get("Authorization") == "Bearer old-access":
			if old.Add(1) == workers {
				close(ready)
			}
			select {
			case <-ready:
				w.WriteHeader(http.StatusUnauthorized)
			case <-ctx.Done():
				w.WriteHeader(http.StatusRequestTimeout)
			}
		case r.URL.Path == "/graphql" && r.Header.Get("Authorization") == "Bearer new-access":
			fresh.Add(1)
			fmt.Fprint(w, `{}`)
		default:
			t.Error("unexpected endpoint or credential")
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer api.Close()
	client, err := NewClient(configFor(api))
	if err != nil {
		t.Fatal(err)
	}
	c := boundReadFixture(api.URL)
	grant := c.AccessGrant()
	store := &cachingStore{fakeStore: newFakeStore(c), grant: &grant}
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, api.URL+"/graphql", strings.NewReader(`{"query":"query { me { id } }"}`))
			if err != nil {
				t.Error(err)
				return
			}
			res, err := NewManager(client, store).DoRead(ctx, req)
			if err != nil {
				t.Error(err)
				return
			}
			defer res.Body.Close()
			if res.StatusCode != http.StatusOK {
				t.Errorf("unexpected read status %d", res.StatusCode)
			}
		})
	}
	wg.Wait()
	t.Logf("old=%d retried=%d rotations=%d protected loads=%d", old.Load(), fresh.Load(), rotations.Load(), store.loads)
	if old.Load() != workers || fresh.Load() != workers || rotations.Load() != 1 || store.loads != 1 {
		t.Fatalf("old=%d retried=%d rotations=%d protected loads=%d", old.Load(), fresh.Load(), rotations.Load(), store.loads)
	}
}

func boundReadFixture(resource string) Credential {
	c := validCredential()
	c.Scope = "read"
	c.Binding = &CredentialBinding{Resource: resource, ClientID: "riido-cli", AccountID: "owner", AuthOrigin: AuthOriginBrowser, KeyFingerprint: strings.Repeat("a", 64)}
	return c
}

// A grant which cannot be used for the retry must never reach the network.
// The protected credential is deliberately unavailable in these cases.
func TestWindowsRead401Boundary(t *testing.T) {
	for name, alter := range map[string]func(*AccessGrant){
		"logout":    func(g *AccessGrant) { *g = AccessGrant{} },
		"session":   func(g *AccessGrant) { g.SessionID = "other-session" },
		"account":   func(g *AccessGrant) { g.Binding.AccountID = "other-account" },
		"key":       func(g *AccessGrant) { g.Binding.KeyFingerprint = strings.Repeat("b", 64) },
		"origin":    func(g *AccessGrant) { g.Binding.AuthOrigin = AuthOriginDesktop },
		"resource":  func(g *AccessGrant) { g.Binding.Resource = "https://other.example" },
		"client":    func(g *AccessGrant) { g.Binding.ClientID = "other" },
		"legacy":    func(g *AccessGrant) { g.Binding = nil },
		"write":     func(g *AccessGrant) { g.Scope = WorkWriteScope },
		"rejected":  func(g *AccessGrant) { g.Rejected = true },
		"unchanged": func(g *AccessGrant) { g.AccessToken = "old-access" },
		"expiring":  func(g *AccessGrant) { g.ExpiresAt = time.Now().Add(time.Second) },
		"type":      func(g *AccessGrant) { g.TokenType = "invalid" },
	} {
		t.Run(name, func(t *testing.T) {
			var requests atomic.Int32
			var store *cachingStore
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if requests.Add(1) != 1 || r.Header.Get("Authorization") != "Bearer old-access" {
					t.Error("unexpected second request")
					w.WriteHeader(http.StatusForbidden)
					return
				}
				unlock, err := store.Lock(r.Context())
				if err != nil {
					t.Error(err)
					return
				}
				defer unlock()
				g := boundReadFixture("http://" + r.Host).AccessGrant()
				g.AccessToken = "other-access"
				alter(&g)
				store.grant = &g
				w.WriteHeader(http.StatusUnauthorized)
			}))
			defer api.Close()
			c := boundReadFixture(api.URL)
			grant := c.AccessGrant()
			store = &cachingStore{fakeStore: newFakeStore(Credential{}), grant: &grant}
			client, err := NewClient(configFor(api))
			if err != nil {
				t.Fatal(err)
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, api.URL+"/identity", nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := NewManager(client, store).Do(t.Context(), req)
			if res != nil {
				res.Body.Close()
			}
			if res != nil || !errors.Is(err, ErrNotAuthenticated) && !errors.Is(err, ErrLoggedOut) && !errors.Is(err, ErrReauthRequired) || requests.Load() != 1 {
				t.Fatalf("unexpected retry: %v, requests=%d", err, requests.Load())
			}
		})
	}
}

func TestWindowsRead401Revoked(t *testing.T) {
	var reads, rotations atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/identity":
			reads.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
		case "/oauth/token":
			rotations.Add(1)
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"invalid_grant"}`)
		default:
			t.Error("unexpected request")
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer api.Close()
	client, err := NewClient(configFor(api))
	if err != nil {
		t.Fatal(err)
	}
	c := boundReadFixture(api.URL)
	grant := c.AccessGrant()
	store := &cachingStore{fakeStore: newFakeStore(c), grant: &grant}
	for _, want := range []error{ErrReauthRequired, ErrNotAuthenticated} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, api.URL+"/identity", nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := NewManager(client, store).Do(t.Context(), req)
		if res != nil {
			res.Body.Close()
		}
		if res != nil || !errors.Is(err, want) || store.grant != nil || store.present || reads.Load() != 1 || rotations.Load() != 1 {
			t.Fatalf("revoked login: err=%v reads=%d rotations=%d", err, reads.Load(), rotations.Load())
		}
	}
}

// A replacement cache is enough evidence to stop. Its expiry must not cause
// the original command to ask for access to the replacement's login.
func TestWindowsReadRetrySwitch(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
		for _, mode := range []string{"same", "session", "expired-session", "account", "origin", "installation"} {
			t.Run(fmt.Sprintf("%d/%s", status, mode), func(t *testing.T) {
				var calls atomic.Int32
				var store *cachingStore
				api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					n := calls.Add(1)
					if r.URL.Path != "/graphql" || r.Method != http.MethodPost {
						t.Error("unexpected network operation")
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					if n == 1 {
						unlock, err := store.Lock(r.Context())
						if err != nil {
							t.Error(err)
							return
						}
						defer unlock()
						next := boundReadFixture("http://" + r.Host)
						next.AccessToken = "rotated"
						switch mode {
						case "session", "expired-session":
							next.SessionID = "replacement"
						case "account":
							next.Binding.AccountID = "replacement"
						case "origin":
							next.Binding.AuthOrigin = AuthOriginDesktop
						case "installation":
							next.Binding.KeyFingerprint = strings.Repeat("b", 64)
						}
						if mode == "expired-session" {
							next.ExpiresAt = time.Now().Add(-time.Hour)
						}
						if err := store.Save(r.Context(), next); err != nil {
							t.Error(err)
						}
						w.Header().Set("Retry-After", "0")
						w.WriteHeader(status)
						return
					}
					if n != 2 || mode != "same" || r.Header.Get("Authorization") != "Bearer rotated" {
						t.Error("unexpected retry")
					}
					w.WriteHeader(http.StatusOK)
				}))
				defer api.Close()
				c := boundReadFixture(api.URL)
				grant := c.AccessGrant()
				store = &cachingStore{fakeStore: newFakeStore(c), grant: &grant}
				client, err := NewClient(configFor(api))
				if err != nil {
					t.Fatal(err)
				}
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, api.URL+"/graphql", strings.NewReader(`{"query":"query { me { id } }"}`))
				if err != nil {
					t.Fatal(err)
				}
				res, err := NewManager(client, store).DoRead(t.Context(), req)
				if res != nil {
					res.Body.Close()
				}
				if store.loads != 0 {
					t.Fatalf("opened protected login %d times", store.loads)
				}
				if mode == "same" {
					if err != nil || res == nil || res.StatusCode != http.StatusOK || calls.Load() != 2 {
						t.Fatalf("same-login retry: %v, calls=%d", err, calls.Load())
					}
				} else if !errors.Is(err, ErrLoggedOut) || res != nil || calls.Load() != 1 {
					t.Fatalf("login switch: %v, calls=%d", err, calls.Load())
				}
			})
		}
	}
}
