//go:build windows

package securecredential

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"syscall"
	"time"
	"unsafe"
)

// A distinct RSA-3072 credential key wraps random per-write AES-256 keys.
// The registry contains the OAEP ciphertext, GCM nonce and authenticated
// ciphertext only. The storage namespace is additionally bound as AAD.
func grantEnvelope(key cngKey, slot string, value []byte, opening bool) ([]byte, error) {
	var content []byte
	var wrapped []byte
	if opening {
		if len(value) < 384+12+16+1 {
			return nil, ErrUnavailable
		}
		var err error
		content, err = key.rsa(value[:384], true)
		if err != nil {
			return nil, err
		}
	} else {
		content = make([]byte, 32)
		if _, err := rand.Read(content); err != nil {
			return nil, err
		}
	}
	defer clear(content)
	block, err := aes.NewCipher(content)
	if err != nil {
		return nil, ErrUnavailable
	}
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	aad := []byte("riido-cli-windows-grant.v1/" + slot)
	if opening {
		return gcm.Open(nil, nil, value[384:], aad)
	}
	wrapped, err = key.rsa(content, false)
	if err != nil {
		return nil, err
	}
	return gcm.Seal(wrapped, nil, value, aad), nil
}

func windowsCredential(req request, value []byte) (any, error) {
	return windowsCredentialWithProvider(req, value, openCNG)
}

func windowsCredentialWithProvider(req request, value []byte, openProvider func() (*cngAPI, error)) (any, error) {
	slot := "grant-" + req.Key
	blob, readErr := readWindowsSlot(slot)
	missing := errors.Is(readErr, ErrNotFound)
	if readErr != nil && !missing {
		return nil, ErrUnavailable
	}
	if req.Operation == "status" {
		return map[string]bool{"present": !missing}, nil
	}
	if !req.Interactive {
		return nil, ErrInteractionRequired
	}
	// An empty repair or login slot has no protected material to delete.
	// Do not create a persistent CNG key just to confirm a no-op.
	if missing && (req.Operation == "load" || req.Operation == "delete") {
		return map[string]bool{"present": false}, nil
	}
	a, err := openProvider()
	if err != nil {
		return nil, err
	}
	defer a.free(a.provider)
	if req.Operation == "installation-key" || req.Operation == "installation-proof" {
		return windowsInstallation(a, req, value)
	}
	// Existing records must never be masked by a newly generated key.
	key, err := a.key("Riido.CLI.Credential.v1."+req.Key, false, missing)
	if err != nil {
		return nil, err
	}
	defer a.free(key.handle)
	if req.Operation == "load" {
		b, err := grantEnvelope(key, slot, blob, true)
		if errors.Is(err, ErrCancelled) {
			return nil, ErrCancelled
		}
		if err != nil || len(b) == 0 || len(b) > maxValueBytes {
			return nil, ErrUnavailable
		}
		defer clear(b)
		return map[string]any{"present": true, "value": base64.StdEncoding.EncodeToString(b)}, nil
	}
	if err := key.confirm(); err != nil {
		return nil, err
	}
	switch req.Operation {
	case "confirm":
		return map[string]bool{"confirmed": true}, nil
	case "delete":
		return map[string]bool{"present": false}, setRegistryBinary(slot, nil)
	case "save":
		b, err := grantEnvelope(key, slot, value, false)
		if err != nil {
			return nil, err
		}
		return map[string]bool{"present": true}, setRegistryBinary(slot, b)
	}
	return nil, ErrUnavailable
}

func windowsInstallation(a *cngAPI, req request, value []byte) (any, error) {
	slot := "installation-" + req.Key
	var proof InstallationProof
	switch req.Operation {
	case "installation-key":
		fields, err := installationObject(value, "resource", "client_id")
		var scope struct {
			Resource string
			ClientID string `json:"client_id"`
		}
		if err != nil || len(fields) != 2 || json.Unmarshal(value, &scope) != nil || !installationResource(scope.Resource) || scope.ClientID != "riido-cli" || req.Key != installationStorageKey(scope.Resource) {
			return nil, ErrUnavailable
		}
	case "installation-proof":
		var err error
		proof, err = nativeInstallationProof(req.Key, value)
		if err != nil {
			return nil, err
		}
	default:
		return nil, ErrUnavailable
	}
	expected, err := readWindowsSlot(slot)
	missing := errors.Is(err, ErrNotFound)
	if err != nil && !missing || missing && req.Operation != "installation-key" {
		return nil, ErrUnavailable
	}
	key, err := a.key("Riido.CLI.Installation.v1."+req.Key, true, missing)
	if err != nil {
		return nil, err
	}
	defer a.free(key.handle)
	pub, err := key.public()
	if err != nil || (!missing && !bytes.Equal(expected, []byte(pub.KeyFingerprint))) {
		return nil, ErrUnavailable
	}
	if req.Operation == "installation-key" {
		// Reading a public key alone is not evidence of native confirmation.
		var nonce [32]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return nil, err
		}
		if _, err := key.signature(installationFrame([]byte("riido-cli-confirm-installation.v1"), nonce[:])); err != nil {
			return nil, err
		}
		if missing {
			err = setRegistryBinary(slot, []byte(pub.KeyFingerprint))
		}
		return pub, err
	}
	msg, err := proof.message(pub, time.Now())
	if err != nil {
		return nil, err
	}
	scope := proof.Scope
	if scope == "" {
		scope = "read"
	}
	// Microsoft Software KSP consumes this transient context on this key handle.
	label, err := syscall.UTF16FromString("Authorize Riido CLI (" + scope + ")")
	if err != nil || key.set("Use Context", unsafe.Pointer(&label[0]), uintptr(len(label)*2)) != nil {
		return nil, ErrUnavailable
	}
	sig, err := key.signature(msg)
	if err != nil {
		return nil, err
	}
	if !time.Unix(proof.ExpiresAt, 0).After(time.Now()) {
		return nil, ErrUnavailable
	}
	return map[string]string{"algorithm": InstallationKeyAlgorithm, "signature": base64.RawURLEncoding.EncodeToString(sig)}, nil
}
