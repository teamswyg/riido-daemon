package userauth

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRejectedWriteWaitsForExplicitRetryAndSharesOneRefresh(t *testing.T) {
	var rotations atomic.Int32
	cfg := configFor(cacheServer(t, &rotations, false))
	cfg.Scopes = []string{WorkManageScope}
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	current := validCredential()
	current.Scope = WorkManageScope
	cached := current.AccessGrant()
	slot := &cachingStore{fakeStore: newFakeStore(current), grant: &cached}
	first := NewManager(client, slot)
	ctx := t.Context()
	consent := func() (Credential, error) {
		t.Error("existing workspace consent was discarded")
		return Credential{}, ErrReauthRequired
	}
	access, err := first.WorkspaceWriteAccess(ctx, current.Scope, consent)
	if err != nil || access.RefreshToken != "" {
		t.Fatal("invalid initial bearer", err)
	}
	if err := first.RejectWorkspaceWrite(ctx, access); err != nil {
		t.Fatal(err)
	}
	if slot.loads != 0 || rotations.Load() != 0 || slot.grant == nil || !slot.grant.Rejected || slot.credential != current {
		t.Fatal("rejection prompted, rotated, or changed protected credentials")
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			got, err := NewManager(client, slot).WorkspaceWriteAccess(ctx, current.Scope, consent)
			if err != nil || got.AccessToken != "new-access" || got.RefreshToken != "" || got.SessionID != current.SessionID {
				t.Errorf("retry did not use refreshed grant: %v", err)
			}
		})
	}
	wg.Wait()
	if rotations.Load() != 1 || slot.grant == nil || slot.grant.Rejected || slot.credential.RefreshToken != "new-refresh" {
		t.Fatal("expected one shared refresh, got", rotations.Load())
	}
	// An old in-flight request can finish after another command renewed.
	if err := first.RejectWorkspaceWrite(ctx, access); err != nil || slot.grant.Rejected || slot.grant.AccessToken != "new-access" {
		t.Fatal("late 401 invalidated renewed access")
	}
}

func TestRejectedWriteDoesNotInvalidateReplacedSession(t *testing.T) {
	old := validCredential()
	old.Scope = WorkWriteScope
	current := old
	current.SessionID = "replacement"
	cached := current.AccessGrant()
	for _, slot := range []CredentialStore{newFakeStore(current), &cachingStore{fakeStore: newFakeStore(current), grant: &cached}} {
		m := NewManager(&Client{config: Config{Scopes: []string{current.Scope}}}, slot)
		if err := m.RejectWorkspaceWrite(t.Context(), old.AccessGrant().credential()); err != nil {
			t.Fatal(err)
		}
		got, err := slot.Load(t.Context())
		if err != nil || got != current {
			t.Fatal("replaced credential changed", err)
		}
		if cache, ok := slot.(AccessCache); ok {
			grant, err := cache.LoadAccess(t.Context())
			if err != nil || grant.Rejected {
				t.Fatal("replacement was marked for refresh", err)
			}
		}
	}
}

type lockedWriteCache struct{ *cachingStore }

func (s *lockedWriteCache) Load(context.Context) (Credential, error) {
	return Credential{}, ErrStoreLocked
}

func TestRejectedWriteCannotBypassLockedStorage(t *testing.T) {
	current := validCredential()
	current.Scope = WorkManageScope
	rejected := current.AccessGrant()
	rejected.Rejected = true
	slot := &lockedWriteCache{&cachingStore{fakeStore: newFakeStore(current), grant: &rejected}}
	m := NewManager(&Client{config: Config{Scopes: []string{current.Scope}}}, slot)
	_, err := m.WorkspaceWriteAccess(t.Context(), current.Scope, func() (Credential, error) {
		t.Fatal("browser consent requested while storage locked")
		return Credential{}, nil
	})
	if !errors.Is(err, ErrStoreLocked) || !slot.grant.Rejected || slot.credential != current {
		t.Fatal("locked storage lost the existing approval or reused rejected bearer", err)
	}
}

func TestWorkspaceUpgradeAndWarmCommandsReuseAccessWithoutProtectedReads(t *testing.T) {
	var rotations atomic.Int32
	cfg := configFor(cacheServer(t, &rotations, false))
	cfg.Scopes = []string{AgentExecuteScope}
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	prior := validCredential()
	prior.Scope = AgentExecuteScope
	prior.ExpiresAt = time.Now().Add(6 * time.Minute)
	saved := prior.AccessGrant()
	slot := &cachingStore{fakeStore: newFakeStore(prior), grant: &saved}
	run := func() {
		t.Helper()
		grant, err := NewManager(client, slot).WorkspaceWriteAccess(t.Context(), prior.Scope, func() (Credential, error) {
			t.Fatal("asked for permission again")
			return Credential{}, ErrReauthRequired
		})
		if err != nil || grant.SessionID != prior.SessionID || grant.RefreshToken != "" || grant.Scope != prior.Scope {
			t.Fatal("lost previous session", err)
		}
	}
	for range 10 {
		run()
	}
	if rotations.Load() != 0 || slot.loads != 0 {
		t.Fatal("protected read on a warm command")
	}
	slot.credential.ExpiresAt = time.Now().Add(-time.Minute)
	slot.grant.ExpiresAt = slot.credential.ExpiresAt
	run()
	if rotations.Load() != 1 || slot.loads != 1 {
		t.Fatal("expected one protected renewal")
	}
	for range 10 {
		run()
	}
	if rotations.Load() != 1 || slot.loads != 1 {
		t.Fatal("renewal or protected read per command")
	}
}
