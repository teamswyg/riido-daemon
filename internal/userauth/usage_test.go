package userauth

import "testing"

func TestUsageDistinguishesNewApprovalAndReuse(t *testing.T) {
	defer ObserveCommandAuth(nil)
	slot := newFakeStore(Credential{})
	c := &Client{config: Config{Scopes: []string{WorkWriteScope}}}
	for i := range 2 {
		var events CommandAuthUsage
		ObserveCommandAuth(&events)
		_, err := NewManager(c, slot).WorkspaceWriteAccess(t.Context(), WorkWriteScope, func() (Credential, error) {
			g := validCredential()
			g.Scope = WorkWriteScope
			return g, nil
		})
		if err != nil || events.NewApproval.Load() != (i == 0) || events.ApprovalReused.Load() != (i == 1) || events.Reauthenticated.Load() {
			t.Fatal(i, err)
		}
	}
}

func TestUsageReloginRequiresAnExistingLogin(t *testing.T) {
	defer ObserveCommandAuth(nil)
	slot := newFakeStore(Credential{})
	for i := range 2 {
		var events CommandAuthUsage
		ObserveCommandAuth(&events)
		if err := NewManager(&Client{}, slot).Login(t.Context(), validCredential()); err != nil {
			t.Fatal(err)
		}
		if !events.Login.Load() || events.Reauthenticated.Load() != (i == 1) {
			t.Fatal("incorrect login classification")
		}
	}
}
