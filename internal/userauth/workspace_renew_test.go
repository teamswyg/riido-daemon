package userauth

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRenewExpiredWorkspaceAccessConcurrentCommands(t *testing.T) {
	var requests atomic.Int32
	cfg := configFor(cacheServer(t, &requests, false))
	cfg.Scopes = []string{AgentExecuteScope}
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	c := validCredential()
	c.Scope = AgentExecuteScope
	c.ExpiresAt = time.Now().Add(-time.Hour)
	g := c.AccessGrant()
	store := &cachingStore{fakeStore: newFakeStore(c), grant: &g}
	var workers sync.WaitGroup
	for range 10 {
		workers.Go(func() {
			if err := NewManager(client, store).RenewExpiredWorkspaceAccess(t.Context(), AgentExecuteScope); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	if requests.Load() != 1 || store.loads != 1 || store.credential.SessionID != c.SessionID || store.credential.RefreshRecoverySecret != "" {
		t.Fatal("parallel commands must share one rotation")
	}
}

func TestRenewExpiredWorkspaceAccessRejectsOtherScopes(t *testing.T) {
	var requests atomic.Int32
	cfg := configFor(cacheServer(t, &requests, false))
	cfg.Scopes = []string{WorkWriteScope}
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	c := validCredential()
	c.Scope = WorkWriteScope
	c.ExpiresAt = time.Now().Add(-time.Hour)
	g := c.AccessGrant()
	store := &cachingStore{fakeStore: newFakeStore(c), grant: &g}
	for _, scope := range []string{"read", "", AgentExecuteScope, "deletion:permanent"} {
		if NewManager(client, store).RenewExpiredWorkspaceAccess(t.Context(), scope) == nil {
			t.Fatal("wrong scope accepted")
		}
	}
	if store.loads != 0 || requests.Load() != 0 {
		t.Fatal("protected credential accessed for wrong scope")
	}
}
