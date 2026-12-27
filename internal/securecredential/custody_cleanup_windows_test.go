package securecredential

import (
	"errors"
	"testing"
)

func TestWindowsCustodyCleanupFailure(t *testing.T) {
	for _, op := range []string{"status", "load", "access-load", "confirm", "installation-proof", "installation-existing-key", "unknown"} {
		var data any = true
		var err error
		windowsCleanupFailure(op, &data, &err)
		if data != nil || !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%s returned a successful read", op)
		}
	}
	for _, op := range []string{"save", "delete", "access-save", "access-delete", "installation-key"} {
		var data any = true
		var err error
		windowsCleanupFailure(op, &data, &err)
		if data != true || err != nil {
			t.Fatalf("%s lost its committed result", op)
		}
	}
	var data any
	err := ErrCancelled
	windowsCleanupFailure("confirm", &data, &err)
	if !errors.Is(err, ErrCancelled) {
		t.Fatal("lost user cancellation")
	}
}
