package standalonecli

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type logoutWindowsNative struct {
	*accessNativeFixture
	statusErr error
	locked    bool
}

func (n *logoutWindowsNative) Status(context.Context) (bool, error) {
	return len(n.raw) > 0, n.statusErr
}

func (n *logoutWindowsNative) DeleteAccess(ctx context.Context) error {
	n.locked = len(n.lock) == 0
	return n.accessNativeFixture.DeleteAccess(ctx)
}

func TestWindowsProtectedLogout(t *testing.T) {
	for _, scenario := range []string{"missing", "pending", "pending-cancel", "cache-failure", "status-failure", "primary-cancel"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			store, n, c := newAccessFixture(t)
			native := &logoutWindowsNative{accessNativeFixture: n}
			store.Native = native
			n.raw = nil
			if err := store.SaveAccess(ctx, c.AccessGrant()); err != nil {
				t.Fatal(err)
			}
			repair := &protectedNativeFixture{}
			store.RepairNative = repair
			switch scenario {
			case "pending":
				repair.raw = []byte("pending")
			case "pending-cancel":
				repair.raw = []byte("pending")
				store.RepairNative = &repairDeleteFailure{repair}
			case "cache-failure":
				n.deleteErr = securecredential.ErrUnavailable
			case "status-failure":
				native.statusErr = securecredential.ErrUnavailable
			case "primary-cancel":
				n.raw = []byte("protected")
				n.loadErr = securecredential.ErrCancelled
			}
			manager := protectedManager(t, store, func(*http.Request) (*http.Response, error) {
				t.Fatal("unexpected network request")
				return nil, nil
			})
			if token, err := manager.AccessToken(ctx); err != nil || token != c.AccessToken {
				t.Fatal("fixture did not reproduce usable cached access", err)
			}
			service := &Service{manager: manager, store: store}
			err := service.Logout(ctx)
			if scenario != "missing" && scenario != "pending" {
				if err == nil || errors.Is(err, ErrLogoutRemoteIncomplete) || len(n.access) == 0 {
					t.Fatal("failed local logout reported success or lost access", err)
				}
				if scenario == "primary-cancel" && (!errors.Is(err, userauth.ErrConfirmationCancelled) || len(n.raw) == 0) {
					t.Fatal("cancellation lost the login or its cause", err)
				}
				if scenario == "pending-cancel" && len(repair.raw) == 0 {
					t.Fatal("pending request lost")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if token, _ := manager.AccessToken(ctx); token != "" || len(n.access) != 0 {
				t.Fatal("logout left usable access without a primary login")
			}
			if !native.locked || n.deletes != 0 || len(repair.raw) != 0 {
				t.Fatal("unsafe cleanup or missing lock")
			}
			if err := service.Logout(ctx); err != nil {
				t.Fatal("repeated logout failed", err)
			}
		})
	}
}
