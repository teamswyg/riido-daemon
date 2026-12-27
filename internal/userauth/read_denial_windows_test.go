package userauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type cancelledWindowsReadStore struct {
	*cachingStore
	cancel bool
}

func (s *cancelledWindowsReadStore) Load(ctx context.Context) (Credential, error) {
	if s.cancel {
		s.loads++
		return Credential{}, ErrConfirmationCancelled
	}
	return s.cachingStore.Load(ctx)
}

func TestWindowsReadDenial(t *testing.T) {
	for _, compound := range []bool{false, true} {
		for _, mode := range []string{"cancel", "retry", "backoff", "forbidden"} {
			t.Run(fmt.Sprintf("compound=%t/%s", compound, mode), func(t *testing.T) {
				var reads, rotations atomic.Int32
				api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/oauth/token":
						rotations.Add(1)
						fmt.Fprint(w, `{"access_token":"new-access","refresh_token":"new-refresh","token_type":"Bearer","expires_in":3600,"refresh_recovery":"v1"}`)
					case "/graphql":
						n := reads.Add(1)
						switch {
						case mode == "forbidden":
							w.WriteHeader(http.StatusForbidden)
						case mode == "backoff" && n == 1:
							w.Header().Set("Retry-After", "0")
							w.WriteHeader(http.StatusServiceUnavailable)
						default:
							w.WriteHeader(http.StatusUnauthorized)
						}
					default:
						t.Error("unexpected endpoint")
						w.WriteHeader(http.StatusBadRequest)
					}
				}))
				defer api.Close()
				client, err := NewClient(configFor(api))
				if err != nil {
					t.Fatal(err)
				}
				c := boundReadFixture(api.URL)
				g := c.AccessGrant()
				store := &cancelledWindowsReadStore{cachingStore: &cachingStore{fakeStore: newFakeStore(c), grant: &g}, cancel: mode == "cancel"}
				ctx := t.Context()
				read := func(do func(context.Context, *http.Request) (*http.Response, error)) error {
					req, err := http.NewRequestWithContext(ctx, http.MethodPost, api.URL+"/graphql", strings.NewReader(`{"query":"query { me { id } }"}`))
					if err != nil {
						return err
					}
					res, err := do(ctx, req)
					if err != nil {
						return err
					}
					defer res.Body.Close()
					if res.StatusCode == http.StatusForbidden && mode == "forbidden" {
						return nil
					}
					if res.StatusCode != http.StatusUnauthorized {
						t.Fatalf("unexpected status %d", res.StatusCode)
					}
					return ErrReauthRequired
				}
				manager := NewManager(client, store)
				if compound {
					err = manager.WithReadSession(ctx, func(s SessionReadClient) error { return read(s.DoRead) })
				} else {
					err = read(manager.DoRead)
				}
				if mode == "forbidden" {
					if err != nil || store.grant.Rejected || reads.Load() != 1 || store.loads != 0 {
						t.Fatal("403 changed the login", err)
					}
					return
				}
				wantErr, wantReads, wantRotations := ErrReauthRequired, int32(2), int32(0)
				if mode == "cancel" {
					wantErr, wantReads = ErrConfirmationCancelled, 1
				}
				if mode == "retry" {
					wantRotations = 1
				}
				if !errors.Is(err, wantErr) || reads.Load() != wantReads || rotations.Load() != wantRotations {
					t.Fatalf("err=%v reads=%d rotations=%d", err, reads.Load(), rotations.Load())
				}
				store.cancel = true
				err = read(NewManager(client, store).DoRead)
				if !errors.Is(err, ErrConfirmationCancelled) || reads.Load() != wantReads || rotations.Load() != wantRotations || store.grant == nil || !store.grant.Rejected {
					t.Fatalf("rejected access was reused or lost: err=%v reads=%d rotations=%d", err, reads.Load(), rotations.Load())
				}
			})
		}
	}
}
