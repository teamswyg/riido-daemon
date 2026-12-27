package userauth

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Exercise the real manager with an in-memory store and a loopback token endpoint.
// This neither enables rolling on Windows nor moves the system clock.
func TestRollingConcurrentRenewalCycles(t *testing.T) {
	for _, scope := range []string{"read", WorkWriteScope, AgentExecuteScope} {
		t.Run(scope, func(t *testing.T) {
			var calls atomic.Int32
			client, store := rollingFixture(t, scope, func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				prev := "test-seed"
				if n > 1 {
					prev = fmt.Sprintf("session-%d", n-1)
				}
				if r.Method != http.MethodPost || r.URL.Path != "/oauth/token" || r.FormValue("grant_type") != sessionRenewalGrant || r.FormValue("session_token") != prev || r.FormValue("refresh_token") != "" || len(r.FormValue("recovery_secret")) != 43 {
					t.Error("wrong rotation sequence")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  fmt.Sprintf("access-%d", n),
					"session_token": fmt.Sprintf("session-%d", n),
					"scope":         scope, "token_type": "Bearer", "expires_in": 86400,
				})
			})
			for i := 1; i <= 120; i++ {
				store.grant.ExpiresAt = time.Now().Add(-time.Minute)
				var workers sync.WaitGroup
				for range 4 {
					workers.Go(func() {
						token, err := NewManager(client, store).AccessToken(t.Context())
						if err != nil || token != fmt.Sprintf("access-%d", i) {
							t.Error("manager failed to reuse renewed access")
						}
					})
				}
				workers.Wait()
				if int(calls.Load()) != i || store.loads != 0 || store.saves != 2*i || store.item.Pending != "" || store.credential.RefreshToken != "old-refresh" || store.item.Token != fmt.Sprintf("session-%d", i) {
					t.Fatalf("rotation, fallback, or concurrency mismatch, cycle %d", i)
				}
			}
		})
	}
}
