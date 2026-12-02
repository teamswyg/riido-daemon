//go:build linux

package securecredential

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestLinuxCustodyFrameBound(t *testing.T) {
	for _, n := range []int{1, 32, maxMessageBytes} {
		b := bytes.Repeat([]byte("x"), n)
		var buf bytes.Buffer
		if err := writeCustodyFrame(&buf, b); err != nil {
			t.Fatal(err)
		}
		got, err := readCustodyFrame(&buf)
		if err != nil || !bytes.Equal(got, b) {
			t.Fatal("frame changed")
		}
	}
	for _, b := range [][]byte{{0, 0, 0, 0}, {0, 1, 0, 1}, {0, 0, 0, 2, 'x'}} {
		if _, err := readCustodyFrame(bytes.NewReader(b)); err == nil {
			t.Fatal("invalid frame accepted")
		}
	}
}

func TestLinuxCustodyRejectsUnconfirmedAndUnknownRequests(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("peer protocol requires an ordinary OS account")
	}
	path := filepath.Join(t.TempDir(), "custody.sock")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	client, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	accepted, err := l.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer accepted.Close()
	file, err := accepted.File()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	fd := int(file.Fd())
	p, err := linuxPeer(fd)
	if err != nil {
		if os.Getenv("RIIDO_CUSTODY_LINUX_CI") != "" {
			t.Fatal("kernel must return a pidfd for the original peer")
		}
		t.Skip("Linux 6.5+ peer pidfd unavailable")
	}
	defer syscall.Close(p.pidfd)
	p.trustedCLI, err = os.Stat("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	if p.uid != uint32(os.Getuid()) || p.pid != int32(os.Getpid()) || !peerAwaiting(fd, p) {
		t.Fatal("incorrect original socket identity")
	}
	dir := t.TempDir()
	for _, tc := range []struct {
		op          string
		interactive bool
		code        string
	}{{"status", false, ""}, {"load", false, "INTERACTION_REQUIRED"}, {"sign", true, "INVALID_REQUEST"}, {"access-load", false, "INVALID_REQUEST"}} {
		raw, _ := json.Marshal(request{Version: 1, Operation: tc.op, Key: string(bytes.Repeat([]byte{'a'}, 64)), Interactive: tc.interactive})
		out := handleLinuxRequest(t.Context(), p, fd, dir, raw)
		var resp response
		if json.Unmarshal(out, &resp) != nil {
			t.Fatal("bad reply")
		}
		if tc.code == "" {
			if !resp.OK || resp.Data.Present == nil || *resp.Data.Present {
				t.Fatal("missing credential status changed")
			}
		} else if resp.OK || resp.Error == nil || resp.Error.Code != tc.code {
			t.Fatal("unexpected decision", tc.op)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatal("unconfirmed request wrote state")
	}
	client.Close()
	if peerAwaiting(fd, p) {
		t.Fatal("disconnected caller could continue")
	}
}

func TestLinuxCustodyTPMSign(t *testing.T) {
	if os.Getenv("RIIDO_CUSTODY_LINUX_CI") == "" {
		t.Skip("isolated software TPM integration")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	dir := t.TempDir()
	sock := filepath.Join(dir, "tpm.sock")
	cmd := exec.CommandContext(ctx, "swtpm", "socket", "--tpm2", "--tpmstate", "dir="+dir, "--server", "type=unixio,path="+sock, "--ctrl", "type=unixio,path="+sock+".ctrl", "--flags", "not-need-init,startup-clear")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	for {
		if _, err := os.Stat(sock); err == nil {
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	tool := tpmTools{dir: t.TempDir(), tcti: "swtpm:path=" + sock, diagnostic: os.Stderr}
	wrapped, err := tool.create(ctx)
	if err != nil {
		t.Fatal("TPM key creation", err)
	}
	k, err := decodeTPMInstallation(wrapped)
	if err != nil {
		t.Fatal(err)
	}
	key, err := k.public()
	if err != nil {
		t.Fatal(err)
	}
	public, err := key.publicKey()
	if err != nil {
		t.Fatal(err)
	}
	tool.dir = t.TempDir()
	msg := []byte("synthetic typed proof input")
	sig, err := tool.sign(ctx, k, msg)
	if err != nil {
		t.Fatal("TPM reload/sign", err)
	}
	hash := sha256.Sum256(msg)
	if !ecdsa.VerifyASN1(public, hash[:], sig) {
		t.Fatal("incorrect ECDSA proof")
	}
	tool.dir = t.TempDir()
	k.Auth[0] ^= 1
	if _, err = tool.sign(ctx, k, msg); err == nil {
		t.Fatal("incorrect authorization signed")
	}
}
