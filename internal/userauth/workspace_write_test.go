package userauth

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestWorkspaceWriteConsentSharedByConcurrentCommands(t *testing.T) {
	for _, scope := range []string{CommentWriteScope, SessionWriteScope, WorkWriteScope, PlanningManageScope} {
		t.Run(scope, func(t *testing.T) { checkConcurrentWriteConsent(t, scope) })
	}
}

func checkConcurrentWriteConsent(t *testing.T, scope string) {
	t.Helper()
	var prompts atomic.Int32
	slot := newFakeStore(Credential{})
	client := &Client{config: Config{Scopes: []string{scope}}}
	authorize := func() (Credential, error) {
		prompts.Add(1)
		g := validCredential()
		g.Scope = scope
		return g, nil
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			g, e := NewManager(client, slot).WorkspaceWriteAccess(t.Context(), scope, authorize)
			if e != nil || g.RefreshToken != "" || g.AccessToken != "old-access" {
				t.Errorf("write access: %v", e)
			}
		})
	}
	wg.Wait()
	if prompts.Load() != 1 {
		t.Fatalf("browser approvals: %d", prompts.Load())
	}
	g, e := NewManager(client, slot).WorkspaceWriteAccess(t.Context(), scope, func() (Credential, error) { t.Fatal("opened background consent"); return Credential{}, nil })
	if e != nil || g.Scope != scope {
		t.Fatal(e)
	}
	_, e = NewManager(client, newFakeStore(Credential{})).WorkspaceWriteAccess(t.Context(), scope, func() (Credential, error) { return Credential{}, ErrReauthRequired })
	if !errors.Is(e, ErrReauthRequired) {
		t.Fatal(e)
	}
}
