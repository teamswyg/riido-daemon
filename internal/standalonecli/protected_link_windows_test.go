package standalonecli

import (
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestWindowsProtectedLinkResume(t *testing.T) {
	for _, mode := range []string{"receipt", "no-request", "cancel", "replaced", "transport"} {
		t.Run(mode, func(t *testing.T) {
			var f *linkFixture
			var calls atomic.Int32
			var original PendingLink
			f = newLinkFixture(t, func(w http.ResponseWriter, r *http.Request) {
				body := linkRequest(t, r)
				if calls.Add(1) != 1 || !strings.HasSuffix(r.URL.Path, "/recover") || body["request_id"] != original.RequestID {
					t.Error("unexpected recovery call")
				}
				if got := f.native.loads.Load(); got != 1 {
					t.Errorf("protected reads before recovery = %d, want 1", got)
				}
				switch mode {
				case "transport":
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				case "replaced":
					if _, err := f.store.RestartPendingLink(r.Context(), original); err != nil {
						t.Error(err)
					}
				}
				linkState(w, body["request_id"], "linked")
			})
			if mode != "no-request" {
				original = f.prepare(t, LinkCreated)
			}
			f.native.loads.Store(0)
			if mode == "cancel" {
				f.native.loadErr = securecredential.ErrCancelled
			}
			result, err := f.service.Link(t.Context(), nil, false)
			if f.native.existing != 0 || f.native.ensures != 0 || f.native.signs != 0 || f.native.deletes != 0 {
				t.Fatal("receipt query touched keys or login")
			}
			if mode == "cancel" || mode == "no-request" {
				if err == nil || result.Linked || calls.Load() != 0 || f.native.loads.Load() != 1 {
					t.Fatal("unexpected prompt or request", err, f.native.loads.Load())
				}
				if mode == "cancel" && !errors.Is(err, userauth.ErrConfirmationCancelled) {
					t.Fatal("cancellation lost", err)
				}
				return
			}
			if calls.Load() != 1 {
				t.Fatal("missing recovery request")
			}
			pending, loadErr := f.store.LoadPendingLink(t.Context(), f.binding.SessionID)
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			switch mode {
			case "receipt":
				if err != nil || !result.Linked || pending != nil {
					t.Fatal("receipt not committed", err)
				}
			case "replaced":
				if err == nil || result.Linked || pending == nil || pending.sameRequest(original) {
					t.Fatal("stale receipt cleared replacement")
				}
			case "transport":
				if err == nil || result.Linked || pending == nil || !pending.sameRequest(original) {
					t.Fatal("lost original request")
				}
			}
		})
	}
}
