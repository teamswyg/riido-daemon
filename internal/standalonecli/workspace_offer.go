package standalonecli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
)

type workspaceOffer struct {
	seen              bool
	remember, release func()
}

type workspaceOffers interface {
	beginWorkspaceOffer(context.Context, string, string) (workspaceOffer, error)
}

// Acquire before the per-scope lock. Concurrent first writes then see the
// grants selected by the first command without starting a second browser.
func (s *ProtectedStore) beginWorkspaceOffer(ctx context.Context, workspace, parent string) (workspaceOffer, error) {
	n, ok := s.Native.(*securecredential.Store)
	if !ok || n == nil || workspace == "" || parent == "" {
		return workspaceOffer{}, securecredential.ErrUnavailable
	}
	key, err := json.Marshal([]string{"riido-cli-workspace-offer.v2", s.Resource, s.authOrigin(), workspace, parent})
	if err != nil {
		return workspaceOffer{}, securecredential.ErrUnavailable
	}
	lock := *n
	lock.Key = protectedItemKey(string(key))
	release, err := lock.Lock(ctx)
	if err != nil {
		return workspaceOffer{}, mapStorageError(err)
	}
	// This empty hint only suppresses optional checkboxes. Errors checking it
	// must never expand a selection, invalidate a grant or bypass consent.
	path := filepath.Join(lock.LockDir, lock.Key+".offered")
	_, err = os.Lstat(path)
	return workspaceOffer{seen: !errors.Is(err, os.ErrNotExist), release: release, remember: func() {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_ = f.Close()
		}
	}}, nil
}
