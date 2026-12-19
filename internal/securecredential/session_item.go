package securecredential

import (
	"context"
	"encoding/base64"
)

// The helper keeps these items in a dedicated non-synchronizing service and
// checks the calling executable separately from ordinary access-cache calls.
func (s *Store) LoadRenewal(ctx context.Context) ([]byte, error) {
	res, err := s.callAccess(ctx, "session-load", nil)
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(*res.Data.Value)
	if err != nil || len(raw) == 0 || len(raw) > maxAccessBytes {
		return nil, ErrUnavailable
	}
	return raw, nil
}

func (s *Store) SaveRenewal(ctx context.Context, b []byte) error {
	if len(b) == 0 || len(b) > maxAccessBytes {
		return ErrUnavailable
	}
	_, err := s.callAccess(ctx, "session-save", b)
	return err
}

func (s *Store) DeleteRenewal(ctx context.Context) error {
	_, err := s.callAccess(ctx, "session-delete", nil)
	return err
}
