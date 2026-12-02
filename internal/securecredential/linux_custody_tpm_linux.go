package securecredential

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// The TPM private blob is encrypted under a fixed parent. Its separate random
// authorization value is sealed along with both blobs in the root-owned vault.
type tpmInstallation struct{ Public, Private, SPKI, Auth []byte }

func decodeTPMInstallation(raw []byte) (tpmInstallation, error) {
	var k tpmInstallation
	if json.Unmarshal(raw, &k) != nil || len(k.Auth) != 32 || len(k.Public) == 0 || len(k.Private) == 0 {
		return tpmInstallation{}, ErrUnavailable
	}
	if _, err := k.public(); err != nil {
		return tpmInstallation{}, err
	}
	return k, nil
}

func (k tpmInstallation) public() (InstallationPublicKey, error) {
	p, err := x509.ParsePKIXPublicKey(k.SPKI)
	ec, ok := p.(*ecdsa.PublicKey)
	if err != nil || !ok || ec.Curve != elliptic.P256() {
		return InstallationPublicKey{}, ErrUnavailable
	}
	point, err := ec.Bytes()
	if err != nil {
		return InstallationPublicKey{}, ErrUnavailable
	}
	hash := sha256.Sum256(point)
	return InstallationPublicKey{Algorithm: InstallationKeyAlgorithm, PublicKey: base64.RawURLEncoding.EncodeToString(point), KeyFingerprint: hex.EncodeToString(hash[:])}, nil
}

type tpmTools struct {
	dir, tcti  string
	diagnostic io.Writer
}

// Only tests supply a software TPM. The service always uses the kernel resource
// manager and absolute distro tool paths. The key password is a private fd.
func (t tpmTools) command(ctx context.Context, name string, auth []byte, args ...string) error {
	cmd := exec.CommandContext(ctx, "/usr/bin/tpm2_"+name, append([]string{"-T", t.tcti}, args...)...)
	cmd.Dir = t.dir
	cmd.Stderr = t.diagnostic
	cmd.Env = []string{"TPM2TOOLS_AUTOFLUSH=yes", "PATH=/usr/sbin:/usr/bin"}
	if auth != nil {
		r, w, err := os.Pipe()
		if err != nil {
			return err
		}
		defer r.Close()
		if _, err = w.Write(auth); err != nil {
			w.Close()
			return err
		}
		if err = w.Close(); err != nil {
			return err
		}
		cmd.ExtraFiles = []*os.File{r}
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("TPM2 %s: %w", name, ErrUnavailable)
	}
	return nil
}

func (t tpmTools) parent(ctx context.Context) error {
	return t.command(ctx, "createprimary", nil, "-C", "o", "-G", "ecc", "-g", "sha256", "-c", "parent.ctx")
}

func (t tpmTools) load(ctx context.Context) error {
	return t.command(ctx, "load", nil, "-C", "parent.ctx", "-u", "child.pub", "-r", "child.priv", "-c", "child.ctx")
}

func (t tpmTools) read(name string) ([]byte, error) { return os.ReadFile(filepath.Join(t.dir, name)) }

func (t tpmTools) create(ctx context.Context) ([]byte, error) {
	if err := t.parent(ctx); err != nil {
		return nil, err
	}
	var entropy [16]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return nil, err
	}
	k := tpmInstallation{Auth: []byte(hex.EncodeToString(entropy[:]))}
	defer clear(k.Auth)
	if err := t.command(ctx, "create", k.Auth, "-C", "parent.ctx", "-G", "ecc256:ecdsa-sha256", "-g", "sha256", "-a", "fixedtpm|fixedparent|sensitivedataorigin|userwithauth|sign", "-p", "file:/proc/self/fd/3", "-u", "child.pub", "-r", "child.priv"); err != nil {
		return nil, err
	}
	if err := t.load(ctx); err != nil {
		return nil, err
	}
	if err := t.command(ctx, "readpublic", nil, "-c", "child.ctx", "-f", "der", "-o", "spki.der"); err != nil {
		return nil, err
	}
	var err error
	if k.Public, err = t.read("child.pub"); err != nil {
		return nil, err
	}
	if k.Private, err = t.read("child.priv"); err != nil {
		return nil, err
	}
	if k.SPKI, err = t.read("spki.der"); err != nil {
		return nil, err
	}
	if _, err := k.public(); err != nil {
		return nil, err
	}
	return json.Marshal(k)
}

func (t tpmTools) sign(ctx context.Context, k tpmInstallation, message []byte) ([]byte, error) {
	if err := t.parent(ctx); err != nil {
		return nil, err
	}
	for n, b := range map[string][]byte{"child.pub": k.Public, "child.priv": k.Private} {
		if err := os.WriteFile(filepath.Join(t.dir, n), b, 0o600); err != nil {
			return nil, err
		}
	}
	if err := t.load(ctx); err != nil {
		return nil, err
	}
	digest := sha256.Sum256(message)
	if err := os.WriteFile(filepath.Join(t.dir, "digest"), digest[:], 0o600); err != nil {
		return nil, err
	}
	if err := t.command(ctx, "sign", k.Auth, "-c", "child.ctx", "-p", "file:/proc/self/fd/3", "-g", "sha256", "-d", "-f", "plain", "-o", "signature", "digest"); err != nil {
		return nil, err
	}
	sig, err := t.read("signature")
	if err != nil {
		return nil, err
	}
	pub, err := k.public()
	if err != nil {
		return nil, err
	}
	key, err := pub.publicKey()
	if err != nil || !ecdsa.VerifyASN1(key, digest[:], sig) {
		return nil, ErrUnavailable
	}
	return sig, nil
}

// Temp files are root-only TPM context blobs, a proof digest and a signature.
// The per-key authorization value is passed on a private pipe, never by path.
func withTPM(ctx context.Context, fn func(tpmTools) ([]byte, error)) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	dir, err := os.MkdirTemp("", "riido-custody-tpm-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	return fn(tpmTools{dir: dir, tcti: "device:/dev/tpmrm0"})
}
