package securecredential

import "context"

// A renewal batch is confined to the two already verified, running helpers
// from this command. No new helper or alternate transport may be used.
type renewalSession struct {
	path              string
	protected, access sessionConn
}

// CurrentSession verifies the signed file once for the batch. Each process
// was also verified by PID before the first message. Pin those exact pipes,
// not just the helper path, until the original command exits.
func (s *Store) CurrentSession(ctx context.Context) *Store {
	if s == nil || !sessionSupported || !s.SharedSession || !s.Interactive || s.run != nil || s.systemTransport != nil || s.renewal != nil {
		return nil
	}
	sessionsMu.Lock()
	batch := &renewalSession{path: s.HelperPath, protected: sessions[s.HelperPath], access: sessions[sessionKey(s.HelperPath, "access-load")]}
	sessionsMu.Unlock()
	if batch.protected == nil || batch.access == nil {
		return nil
	}
	verify := s.verify
	if verify == nil {
		verify = verifyHelper
	}
	if verify(ctx, batch.path) != nil {
		return nil
	}
	bound := *s
	bound.renewal = batch
	return &bound
}

func (b *renewalSession) invoke(ctx context.Context, s *Store, op string, body []byte) ([]byte, error) {
	if ctx.Err() != nil || !s.Interactive || !s.SharedSession || s.HelperPath != b.path {
		return nil, ErrUnavailable
	}
	var conn sessionConn
	switch op {
	case "load", "save", "delete":
		conn = b.protected
	case "access-load", "access-save", "access-delete", "session-load", "session-save", "session-delete":
		conn = b.access
	default:
		return nil, ErrUnavailable
	}
	sessionsMu.Lock()
	active := sessions[b.path] == b.protected && sessions[sessionKey(b.path, "access-load")] == b.access
	sessionsMu.Unlock()
	if !active {
		return nil, ErrUnavailable
	}
	return s.sessionRoundTrip(ctx, sessionKey(b.path, op), op, conn, body)
}

func (s *Store) sessionRoundTrip(ctx context.Context, key, op string, conn sessionConn, body []byte) ([]byte, error) {
	s.observeProtectedRequest(op)
	output, err := conn.roundTrip(ctx, body)
	if err != nil || len(output) > maxMessageBytes {
		dropSession(key, conn)
		return nil, helperInvocationError(err)
	}
	return output, nil
}
