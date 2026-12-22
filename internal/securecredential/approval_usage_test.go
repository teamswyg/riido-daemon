package securecredential

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

func TestUsageCountsOnlyDispatchedInteractiveProtection(t *testing.T) {
	var seen atomic.Bool
	count := 0
	s := testStore(func(context.Context, string, []byte) ([]byte, error) {
		count++
		return []byte(`{"version":1,"ok":false,"error":{"code":"CANCELLED"}}`), nil
	})
	s.ProtectedRequest = &seen
	for _, op := range []string{"status", "access-load", "access-save", "access-delete"} {
		if _, err := s.invoke(t.Context(), op, nil); err != nil || seen.Load() {
			t.Fatalf("%s: seen=%t err=%v", op, seen.Load(), err)
		}
	}
	s.Interactive = false
	if _, err := s.invoke(t.Context(), "load", nil); err != nil || seen.Load() {
		t.Fatalf("non-interactive: seen=%t err=%v", seen.Load(), err)
	}
	s.Interactive = true
	for _, op := range []string{"load", "save", "delete", "confirm", "installation-key", "installation-existing-key", "installation-proof", "installation-device-link-proof", "installation-device-transfer-proof", "installation-device-bootstrap-proof", "installation-repair-proof", "installation-transfer-repair-proof", "installation-same-device-recovery-proof", "installation-terminal-decision-proof"} {
		seen.Store(false)
		if _, err := s.invoke(t.Context(), op, nil); err != nil || !seen.Load() {
			t.Fatalf("%s: seen=%t err=%v", op, seen.Load(), err)
		}
	}
	seen.Store(false)
	before := count
	s.verify = func(context.Context, string) error { return ErrUnavailable }
	if _, err := s.Load(t.Context()); !errors.Is(err, ErrUnavailable) || seen.Load() || count != before {
		t.Fatalf("failed verification: seen=%t err=%v", seen.Load(), err)
	}
	s.systemTransport = func(context.Context, []byte) ([]byte, error) { return nil, ErrCancelled }
	if _, err := s.Load(t.Context()); !errors.Is(err, ErrCancelled) || !seen.Load() {
		t.Fatalf("cancelled broker request: seen=%t err=%v", seen.Load(), err)
	}
}

func TestUsageSharedSessionCombinesProtectedRequests(t *testing.T) {
	started := withFakeSessions(t)
	var seen atomic.Bool
	s := sessionStore(true, true)
	s.ProtectedRequest = &seen
	copyStore := *s
	for _, store := range []*Store{&copyStore, s} {
		if _, err := store.Load(t.Context()); err != nil || !seen.Load() {
			t.Fatalf("session: seen=%t err=%v", seen.Load(), err)
		}
	}
	if len(*started) != 1 || (*started)[0].trips != 2 {
		t.Fatal("did not reuse the helper")
	}
}
