package standalonecli

import (
	"context"
	"errors"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// protectedNativeStore is implemented by the verified native OS helper. There
// is no file or environment credential implementation in the CLI assembly.
type protectedNativeStore interface {
	Lock(context.Context) (func(), error)
	Status(context.Context) (bool, error)
	ConfirmUserPresence(context.Context) error
	EnsureInstallationKey(context.Context, string) (securecredential.InstallationPublicKey, error)
	SignInstallationProof(context.Context, securecredential.InstallationPublicKey, securecredential.InstallationProof) (string, error)
	Load(context.Context) ([]byte, error)
	Save(context.Context, []byte) error
	Delete(context.Context) error
}

type ProtectedStore struct {
	AuthOrigin  string
	CustodyLock interface {
		Lock(context.Context) (func(), error)
	}
	RepairLock interface {
		TryLock(context.Context) (func(), error)
	}
	Native         protectedNativeStore
	RepairNative   protectedRepairNativeStore
	TransferNative protectedRepairNativeStore
	Resource       string
}

func (s *ProtectedStore) Lock(ctx context.Context) (func(), error) {
	if s == nil || s.Native == nil {
		return nil, securecredential.ErrUnavailable
	}
	locker := s.CustodyLock
	if locker == nil {
		if s.authOrigin() != userauth.AuthOriginBrowser {
			return nil, securecredential.ErrUnavailable
		}
		locker = s.Native
	}
	unlock, err := locker.Lock(ctx)
	if err == nil && unlock == nil {
		return nil, securecredential.ErrUnavailable
	}
	return unlock, mapStorageError(err)
}

func (s *ProtectedStore) Status(ctx context.Context) (bool, error) {
	present, err := s.Native.Status(ctx)
	return present, mapStorageError(err)
}

func (s *ProtectedStore) ConfirmUserPresence(ctx context.Context) error {
	return mapStorageError(s.Native.ConfirmUserPresence(ctx))
}

func (s *ProtectedStore) EnsureInstallationKey(ctx context.Context, resource string) (userauth.InstallationKey, error) {
	if s == nil || s.Native == nil {
		return userauth.InstallationKey{}, securecredential.ErrUnavailable
	}
	key, err := s.Native.EnsureInstallationKey(ctx, resource)
	return userauth.InstallationKey(key), mapStorageError(err)
}

func (s *ProtectedStore) SignInstallationProof(ctx context.Context, key userauth.InstallationKey, proof userauth.InstallationProof) (string, error) {
	if s == nil || s.Native == nil {
		return "", securecredential.ErrUnavailable
	}
	signature, err := s.Native.SignInstallationProof(ctx, securecredential.InstallationPublicKey(key), securecredential.InstallationProof(proof))
	return signature, mapStorageError(err)
}

func (s *ProtectedStore) Load(ctx context.Context) (userauth.Credential, error) {
	record, err := s.loadRecord(ctx)
	return record.Credential, err
}

// Save is called under CredentialStore.Lock by the authentication manager.
// Reloading under that same lock preserves pending state across token rotation.
func (s *ProtectedStore) Save(ctx context.Context, credential userauth.Credential) error {
	if !s.acceptsCredential(credential) {
		return securecredential.ErrUnavailable
	}
	record, err := s.loadRecord(ctx)
	if err != nil && !errors.Is(err, userauth.ErrNotAuthenticated) {
		return err
	}
	if err == nil && record.Credential.SessionID == credential.SessionID && !userauth.SameCredentialBinding(record.Credential.Binding, credential.Binding) {
		return securecredential.ErrUnavailable
	}
	if err != nil || record.Credential.SessionID != credential.SessionID {
		record = protectedSession{SchemaVersion: protectedSessionVersion}
	}
	return s.commitCredential(ctx, record.PendingLink, credential)
}

// Both login replacement and rotation use the same protected write protocol.
func (s *ProtectedStore) commitCredential(ctx context.Context, pending *PendingLink, credential userauth.Credential) error {
	record := protectedSession{SchemaVersion: protectedSessionVersion, Credential: credential, PendingLink: pending}
	// Clear the access cache before the protected record changes, so an
	// interrupted or ambiguous save never leaves another login's or a rotated
	// grant readable without user presence; reads then fall back to the
	// protected record until syncAccess writes the saved grant.
	if err := s.clearAccess(ctx); err != nil {
		return err
	}
	if err := s.saveRecord(ctx, record); err != nil {
		return err
	}
	if userauth.RollingClient() {
		if enrollment, ok := credential.Enrollment(s.Resource); ok {
			// The primary is authoritative and has already committed. If the
			// optional enrollment fails, do not revoke this working login.
			if e := s.SaveRenewal(ctx, enrollment); e != nil {
				_ = s.DeleteRenewal(ctx)
			}
		}
	}
	s.syncAccess(ctx, credential)
	return nil
}

func (s *ProtectedStore) loadRecord(ctx context.Context) (protectedSession, error) {
	if s == nil || s.Native == nil {
		return protectedSession{}, securecredential.ErrUnavailable
	}
	raw, err := s.Native.Load(ctx)
	if err != nil {
		return protectedSession{}, mapStorageError(err)
	}
	record, err := decodeProtectedSession(raw)
	if err == nil && (!s.acceptsCredential(record.Credential) || record.PendingLink != nil && record.PendingLink.Resource != s.Resource) {
		return protectedSession{}, securecredential.ErrUnavailable
	}
	return record, err
}

func (s *ProtectedStore) authOrigin() string {
	if s != nil && s.AuthOrigin == "" {
		return userauth.AuthOriginBrowser
	}
	if s == nil {
		return ""
	}
	return s.AuthOrigin
}

func (s *ProtectedStore) acceptsCredential(credential userauth.Credential) bool {
	origin := s.authOrigin()
	if credential.Binding == nil {
		return origin == userauth.AuthOriginBrowser
	}
	b := credential.Binding
	return b.Valid() && b.Resource == s.Resource && b.AuthOrigin == origin
}

func (s *ProtectedStore) saveRecord(ctx context.Context, record protectedSession) error {
	raw, err := encodeProtectedSession(record)
	if err != nil {
		return err
	}
	return mapStorageError(s.Native.Save(ctx, raw))
}

func (s *ProtectedStore) Delete(ctx context.Context) error {
	if err := s.clearAccess(ctx); err != nil {
		return err
	}
	if userauth.RollingClient() {
		if err := s.DeleteRenewal(ctx); err != nil {
			return err
		}
	}
	return mapStorageError(s.Native.Delete(ctx))
}

func mapStorageError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, securecredential.ErrNotFound):
		return userauth.ErrNotAuthenticated
	case errors.Is(err, securecredential.ErrCancelled):
		return userauth.ErrConfirmationCancelled
	case errors.Is(err, securecredential.ErrInteractionRequired):
		return userauth.ErrStoreLocked
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return securecredential.ErrUnavailable
	}
}
