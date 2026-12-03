package securecredential

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type linuxCustodyState struct{ dir string }

// The only data written under StateDirectory is TPM2-encrypted. systemd-creds
// authenticates the UID, operation namespace and slot in its credential name.
func (s linuxCustodyState) crypt(ctx context.Context, name string, input []byte, encrypt bool) ([]byte, error) {
	args := []string{"decrypt", "--name=" + name}
	if encrypt {
		args = []string{"encrypt", "--name=" + name, "--with-key=tpm2", "--tpm2-device=/dev/tpmrm0"}
	}
	args = append(args, "-", "-")
	cmd := exec.CommandContext(ctx, "/usr/bin/systemd-creds", args...)
	cmd.Stdin = bytes.NewReader(input)
	var out limitedOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil || out.overflow {
		return nil, ErrUnavailable
	}
	return out.Bytes(), nil
}

func (s linuxCustodyState) read(ctx context.Context, name string) ([]byte, error) {
	f, err := os.Open(filepath.Join(s.dir, name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxMessageBytes+1))
	if err != nil || len(b) > maxMessageBytes {
		return nil, ErrUnavailable
	}
	return s.crypt(ctx, name, b, false)
}

func (s linuxCustodyState) syncDir() error {
	f, err := os.Open(s.dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func (s linuxCustodyState) write(ctx context.Context, name string, value []byte) error {
	encrypted, err := s.crypt(ctx, name, value, true)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err = f.Write(encrypted); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), filepath.Join(s.dir, name)); err != nil {
		return err
	}
	return s.syncDir()
}

func (s linuxCustodyState) perform(ctx context.Context, name string, req request, value []byte) (any, error) {
	grant := name + "-grant"
	if isAccessOperation(req.Operation) {
		grant = name + "-access"
	}
	switch req.Operation {
	case "status":
		_, err := os.Stat(filepath.Join(s.dir, grant))
		if errors.Is(err, os.ErrNotExist) {
			return map[string]bool{"present": false}, nil
		}
		return map[string]bool{"present": true}, err
	case "confirm":
		return map[string]bool{"confirmed": true}, nil
	case "load", "access-load":
		b, err := s.read(ctx, grant)
		if errors.Is(err, os.ErrNotExist) && req.Operation == "load" {
			return map[string]bool{"present": false}, nil
		}
		if errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if err != nil || len(b) == 0 || len(b) > maxValueBytes {
			return nil, ErrUnavailable
		}
		defer clear(b)
		return map[string]any{"present": true, "value": base64.StdEncoding.EncodeToString(b)}, nil
	case "save", "access-save":
		if req.Operation == "access-save" && !validCachedAccess(value) {
			return nil, ErrUnavailable
		}
		return map[string]bool{"present": true}, s.write(ctx, grant, value)
	case "delete", "access-delete":
		err := os.Remove(filepath.Join(s.dir, grant))
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		} else if err == nil {
			err = s.syncDir()
		}
		return map[string]bool{"present": false}, err
	case "installation-key":
		fields, err := installationObject(value, "resource", "client_id")
		var scope struct {
			Resource string
			ClientID string `json:"client_id"`
		}
		if err != nil || len(fields) != 2 || json.Unmarshal(value, &scope) != nil || scope.ClientID != "riido-cli" || !installationResource(scope.Resource) || req.Key != installationStorageKey(scope.Resource) {
			return nil, ErrUnavailable
		}
		wrapped, err := s.read(ctx, name+"-install")
		if errors.Is(err, os.ErrNotExist) {
			wrapped, err = withTPM(ctx, func(t tpmTools) ([]byte, error) { return t.create(ctx) })
			if err == nil {
				err = s.write(ctx, name+"-install", wrapped)
			}
		}
		if err != nil {
			return nil, err
		}
		defer clear(wrapped)
		key, err := decodeTPMInstallation(wrapped)
		if err != nil {
			return nil, err
		}
		return key.public()
	case "installation-proof":
		proof, err := nativeInstallationProof(req.Key, value)
		if err != nil {
			return nil, err
		}
		wrapped, err := s.read(ctx, name+"-install")
		if err != nil {
			return nil, err
		}
		defer clear(wrapped)
		key, err := decodeTPMInstallation(wrapped)
		if err != nil {
			return nil, err
		}
		pub, err := key.public()
		if err != nil {
			return nil, err
		}
		message, err := proof.message(pub, time.Now())
		if err != nil {
			return nil, err
		}
		sig, err := withTPM(ctx, func(t tpmTools) ([]byte, error) { return t.sign(ctx, key, message) })
		if err != nil || !time.Unix(proof.ExpiresAt, 0).After(time.Now()) {
			return nil, ErrUnavailable
		}
		return map[string]string{"algorithm": InstallationKeyAlgorithm, "signature": base64.RawURLEncoding.EncodeToString(sig)}, nil
	}
	return nil, ErrUnavailable
}
