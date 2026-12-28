//go:build riido_windows_renewal

package standalonecli

import (
	"context"
	"errors"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
)

type windowsRenewalFixture struct {
	*logoutWindowsNative
	deleted int
	fail    bool
}

func (f *windowsRenewalFixture) LoadRenewal(context.Context) ([]byte, error) {
	return nil, securecredential.ErrNotFound
}

func (f *windowsRenewalFixture) SaveRenewal(context.Context, []byte) error {
	return securecredential.ErrUnavailable
}

func (f *windowsRenewalFixture) DeleteRenewal(context.Context) error {
	f.deleted++
	if f.fail {
		return securecredential.ErrUnavailable
	}
	return nil
}

func TestWindowsRenewalOrphanLogout(t *testing.T) {
	for _, fail := range []bool{false, true} {
		s, n, _ := newAccessFixture(t)
		n.raw = nil
		f := &windowsRenewalFixture{logoutWindowsNative: &logoutWindowsNative{accessNativeFixture: n}, fail: fail}
		s.Native = f
		s.RepairNative = &protectedNativeFixture{}
		unlock, e := s.Lock(t.Context())
		if e != nil {
			t.Fatal(e)
		}
		handled, e := s.LogoutIfAbsentLocked(t.Context())
		unlock()
		if !handled || !f.locked || f.deleted != 1 || (fail && !errors.Is(e, securecredential.ErrUnavailable)) || (!fail && e != nil) {
			t.Fatalf("cleanup failed: %v", e)
		}
	}
}
