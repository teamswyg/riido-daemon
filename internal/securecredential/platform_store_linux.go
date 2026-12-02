package securecredential

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"syscall"
)

const linuxCustodySocket = "/run/riido-cli-custody.sock"

func NewPlatformStore(_ string, locks string, interactive bool) Store {
	return Store{LockDir: locks, Interactive: interactive, systemTransport: callLinuxCustody}
}

func readCustodyFrame(r io.Reader) ([]byte, error) {
	var size [4]byte
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return nil, ErrUnavailable
	}
	n := binary.BigEndian.Uint32(size[:])
	if n == 0 || n > maxMessageBytes {
		return nil, ErrUnavailable
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}

func writeCustodyFrame(w io.Writer, b []byte) error {
	if len(b) == 0 || len(b) > maxMessageBytes {
		return ErrUnavailable
	}
	frame := binary.BigEndian.AppendUint32(nil, uint32(len(b)))
	frame = append(frame, b...)
	n, err := w.Write(frame)
	if err != nil || n != len(frame) {
		return ErrUnavailable
	}
	return nil
}

func callLinuxCustody(ctx context.Context, request []byte) ([]byte, error) {
	// Once credential access starts, ordinary same-user processes must not
	// attach to the CLI to read the decrypted grant from process memory.
	const prSetDumpable = 4
	if _, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, prSetDumpable, 0, 0, 0, 0, 0); errno != 0 {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, helperTimeout)
	defer cancel()
	var dialer net.Dialer
	c, err := dialer.DialContext(ctx, "unix", linuxCustodySocket)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if until, ok := ctx.Deadline(); ok {
		if err := c.SetDeadline(until); err != nil {
			return nil, ErrUnavailable
		}
	}
	fd, err := c.(*net.UnixConn).SyscallConn()
	if err != nil {
		return nil, ErrUnavailable
	}
	var peer *syscall.Ucred
	if err := fd.Control(func(s uintptr) { peer, _ = syscall.GetsockoptUcred(int(s), syscall.SOL_SOCKET, syscall.SO_PEERCRED) }); err != nil || peer == nil || peer.Uid != 0 {
		return nil, ErrUnavailable
	}
	if err := writeCustodyFrame(c, request); err != nil {
		return nil, ErrUnavailable
	}
	out, err := readCustodyFrame(c)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrUnavailable
	}
	return out, nil
}
