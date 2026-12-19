package userauth

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
)

func TestRollingTransientResponseKeepsLogin(t *testing.T) {
	for _, status := range []int{http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusServiceUnavailable} {
		for _, code := range []string{"invalid_grant", "invalid_token"} {
			t.Run(http.StatusText(status)+"/"+code, func(t *testing.T) {
				var calls atomic.Int32
				var pending atomic.Value
				client, store := rollingFixture(t, "read", func(w http.ResponseWriter, r *http.Request) {
					if r.FormValue("grant_type") != sessionRenewalGrant {
						t.Error("transient failure reached protected login")
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					if calls.Add(1) == 1 {
						pending.Store(r.FormValue("recovery_secret"))
						w.WriteHeader(status)
						_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
						return
					}
					if prev, _ := pending.Load().(string); prev == "" || r.FormValue("recovery_secret") != prev {
						t.Error("retry did not reuse original transaction")
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "renewed", "session_token": "rotated", "scope": "read", "token_type": "Bearer", "expires_in": 3600})
				})
				token, err := NewManager(client, store).AccessToken(t.Context())
				var failure *Error
				if token != "" || !errors.As(err, &failure) || !failure.Retryable || errors.Is(err, ErrReauthRequired) || store.loads != 0 || store.item.Pending == "" || !store.present || calls.Load() != 1 {
					t.Fatal("temporary error did not preserve silent renewal")
				}
				token, err = NewManager(client, store).AccessToken(t.Context())
				if err != nil || token != "renewed" || store.loads != 0 || store.item.Pending != "" || calls.Load() != 2 {
					t.Fatal("next command did not resume the same renewal")
				}
			})
		}
	}
}
