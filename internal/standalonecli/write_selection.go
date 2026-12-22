package standalonecli

import (
	"context"
	"crypto/rand"
	"slices"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type writeSlots interface {
	workspaceWriteStore(string, string, string) (userauth.CredentialStore, error)
}
type presence interface {
	Status(context.Context) (bool, error)
}

// Status checks existence only. Never unlock or renew another scope to
// construct the list. Only the first request offers a bundle. Never reselect declined scopes.
func missingScopes(ctx context.Context, slots writeSlots, workspace, parent, required string) []string {
	all := userauth.EverydayWriteScopes()
	if !slices.Contains(all, required) {
		return nil
	}
	var missing []string
	previous := []string{userauth.WorkWriteScope, userauth.WorkManageScope, userauth.WorkDatesScope, userauth.CommentWriteScope, userauth.ReactionWriteScope}
	hadPrevious := false
	for _, s := range all {
		if s == required {
			continue
		}
		slot, err := slots.workspaceWriteStore(workspace, parent, s)
		status, ok := slot.(presence)
		if err != nil || !ok {
			return nil
		}
		present, err := status.Status(ctx)
		if err != nil {
			return nil
		}
		if present {
			hadPrevious = hadPrevious || slices.Contains(previous, s)
			continue
		}
		missing = append(missing, s)
	}
	// An older client already offered this group. Do not preselect any
	// permissions the user might have cleared in the earlier dialog.
	if hadPrevious {
		missing = slices.DeleteFunc(missing, func(s string) bool { return slices.Contains(previous, s) })
	}
	return missing
}

func discardSelection(ctx context.Context, client *userauth.Client, items []userauth.Credential) {
	if len(items) == 0 {
		return
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	for _, item := range items {
		_ = client.Revoke(cleanup, item.RefreshToken)
	}
}

func saveSelection(ctx context.Context, client *userauth.Client, slots writeSlots, workspace, parent string, items []userauth.Credential) error {
	for n, item := range items {
		saved, err := saveAdditional(ctx, slots, workspace, parent, item)
		if err != nil {
			discardSelection(ctx, client, items[n:])
			return err
		}
		if !saved {
			discardSelection(ctx, client, items[n:n+1])
		}
	}
	return nil
}

func saveAdditional(ctx context.Context, slots writeSlots, workspace, parent string, item userauth.Credential) (bool, error) {
	slot, err := slots.workspaceWriteStore(workspace, parent, item.Scope)
	if err != nil {
		return false, userauth.ErrStoreLocked
	}
	status, ok := slot.(presence)
	if !ok {
		return false, userauth.ErrStoreLocked
	}
	unlock, err := slot.Lock(ctx)
	if err != nil || unlock == nil {
		return false, userauth.ErrStoreLocked
	}
	defer unlock()
	present, err := status.Status(ctx)
	if err != nil {
		return false, userauth.ErrStoreLocked
	}
	if present {
		return false, nil
	}
	item.SessionID = rand.Text()
	if err = slot.Save(ctx, item); err != nil {
		return false, userauth.ErrStoreLocked
	}
	return true, nil
}
