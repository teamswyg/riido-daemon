package userauth

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestWorkspaceWriteConsentSharedByConcurrentCommands(t *testing.T) {
	var prompts atomic.Int32
	slot := newFakeStore(Credential{})
	client := &Client{config: Config{Scopes: []string{CommentWriteScope}}}
	authorize := func() (Credential, error) {
		prompts.Add(1)
		g := validCredential()
		g.Scope = CommentWriteScope
		return g, nil
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			g, e := NewManager(client, slot).WorkspaceWriteAccess(t.Context(), CommentWriteScope, authorize)
			if e != nil || g.RefreshToken != "" || g.AccessToken != "old-access" {
				t.Errorf("write access: %v", e)
			}
		}()
	}
	wg.Wait()
	if prompts.Load() != 1 {
		t.Fatalf("browser approvals: %d", prompts.Load())
	}
	g, e := NewManager(client, slot).WorkspaceWriteAccess(t.Context(), CommentWriteScope, func() (Credential, error) { t.Fatal("opened background consent"); return Credential{}, nil })
	if e != nil || g.Scope != CommentWriteScope {
		t.Fatal(e)
	}
	_, e = NewManager(client, newFakeStore(Credential{})).WorkspaceWriteAccess(t.Context(), CommentWriteScope, func() (Credential, error) { return Credential{}, ErrReauthRequired })
	if !errors.Is(e, ErrReauthRequired) {
		t.Fatal(e)
	}
}
