package standalonecli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type renewalNative interface {
	LoadRenewal(context.Context) ([]byte, error)
	SaveRenewal(context.Context, []byte) error
	DeleteRenewal(context.Context) error
}

func (s *ProtectedStore) validRenewal(r userauth.Renewal) bool {
	return r.Version == 1 && r.Resource != "" && r.Resource == s.Resource && r.Scope != "" && r.SessionID != "" && r.Token != "" && s.acceptsCredential(userauth.Credential{Binding: r.Binding})
}

func (s *ProtectedStore) LoadRenewal(ctx context.Context) (userauth.Renewal, error) {
	n, ok := s.Native.(renewalNative)
	if !ok {
		return userauth.Renewal{}, userauth.ErrNotAuthenticated
	}
	raw, err := n.LoadRenewal(ctx)
	if errors.Is(err, securecredential.ErrUnsupported) {
		return userauth.Renewal{}, userauth.ErrNotAuthenticated
	}
	if err != nil {
		return userauth.Renewal{}, mapStorageError(err)
	}
	var r userauth.Renewal
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&r) != nil || decoder.Decode(new(any)) != io.EOF || !s.validRenewal(r) {
		return userauth.Renewal{}, securecredential.ErrUnavailable
	}
	return r, nil
}

func (s *ProtectedStore) SaveRenewal(ctx context.Context, r userauth.Renewal) error {
	n, ok := s.Native.(renewalNative)
	if !ok || !s.validRenewal(r) {
		return securecredential.ErrUnavailable
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return securecredential.ErrUnavailable
	}
	return mapStorageError(n.SaveRenewal(ctx, raw))
}

func (s *ProtectedStore) DeleteRenewal(ctx context.Context) error {
	n, ok := s.Native.(renewalNative)
	if !ok {
		return nil
	}
	err := n.DeleteRenewal(ctx)
	if errors.Is(err, securecredential.ErrNotFound) || errors.Is(err, securecredential.ErrUnsupported) {
		return nil
	}
	return mapStorageError(err)
}
