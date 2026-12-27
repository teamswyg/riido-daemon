package securecredential

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestWindowsCustodyConfirmationCancellation(t *testing.T) {
	for _, tc := range []struct {
		name                string
		silent, interactive uint32
		prompts             int
		want                error
	}{
		{"cancel", cngSilentContext, 0x80090036, 1, ErrCancelled},
		{"unknown", cngSilentContext, 0x80090020, 1, ErrUnavailable},
		{"silent success", 0, 0, 0, ErrUnavailable},
		{"unexpected silent cancellation", 0x80090036, 0, 0, ErrUnavailable},
		{"confirmed", cngSilentContext, 0, 1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls, prompts := 0, 0
			err := confirmWindowsOperation(func(flags uintptr) uint32 {
				calls++
				if flags == cngSilent && calls == 1 {
					return tc.silent
				}
				if flags != 0 || calls != 2 {
					t.Fatal("unexpected confirmation retry")
				}
				prompts++
				return tc.interactive
			})
			if !errors.Is(err, tc.want) || prompts != tc.prompts || calls != 1+tc.prompts {
				t.Fatalf("calls=%d prompts=%d error=%v", calls, prompts, err)
			}
			if tc.want == nil {
				return
			}
			dispatches := 0
			store := testStore(func(context.Context, string, []byte) ([]byte, error) {
				dispatches++
				var out bytes.Buffer
				if e := writeWindowsResponse(&out, nil, err); e != nil {
					return nil, e
				}
				return out.Bytes(), nil
			})
			store.Interactive = true
			if got := store.ConfirmUserPresence(t.Context()); !errors.Is(got, tc.want) || dispatches != 1 {
				t.Fatalf("helper result=%v dispatches=%d", got, dispatches)
			}
		})
	}
}
