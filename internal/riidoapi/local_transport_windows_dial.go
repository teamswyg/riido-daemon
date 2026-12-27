//go:build windows

package riidoapi

import (
	"context"
	"errors"
	"net"
	"syscall"
	"time"
)

func dialNamedPipe(ctx context.Context, path string) (net.Conn, error) {
	if err := validateWindowsNamedPipePath(path); err != nil {
		return nil, err
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	for {
		conn, err := tryDialNamedPipe(name, path)
		if err == nil {
			return conn, nil
		}
		var errno syscall.Errno
		ok := errors.As(err, &errno)
		if !ok || (errno != errorPipeBusy && errno != errorFileNotFound) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func tryDialNamedPipe(name *uint16, path string) (net.Conn, error) {
	// os.NewFile needs an overlapped handle for Go to enforce client
	// deadlines, including the device link and idle shutdown exchanges.
	handle, err := syscall.CreateFile(
		name,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL|syscall.FILE_FLAG_OVERLAPPED,
		0,
	)
	if err != nil {
		return nil, err
	}
	return newNamedPipeConn(handle, path), nil
}

// WindowsNamedPipeAbsent reports a single observation, without retrying.
// The normal client retries both busy and absent pipes until the same deadline.
func WindowsNamedPipeAbsent(path string) bool {
	if validateWindowsNamedPipePath(path) != nil {
		return false
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	conn, err := tryDialNamedPipe(name, path)
	if err == nil {
		_ = conn.Close()
		return false
	}
	return errors.Is(err, errorFileNotFound)
}
