//go:build riido_windows_renewal

package securecredential

import (
	"context"
	"errors"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// Retain the original handle for peer queries. File.Fd would detach the
// overlapped pipe from Go's poller and break read/write deadlines.
type renewalConn struct {
	*os.File
	handle syscall.Handle
}

var renewalKernel = syscall.NewLazyDLL("kernel32.dll")

func peerPID(c *renewalConn, query string) uint32 {
	var pid uint32
	ok, _, _ := renewalKernel.NewProc(query).Call(uintptr(c.handle), uintptr(unsafe.Pointer(&pid)))
	runtime.KeepAlive(c)
	if ok == 0 {
		return 0
	}
	return pid
}

func dialRenewal(ctx context.Context, path string) (*renewalConn, error) {
	// SECURITY_SQOS_PRESENT with SecurityAnonymous, no create-instance permission.
	const flags = syscall.FILE_FLAG_OVERLAPPED | 0x100000
	ctx, cancel := context.WithTimeout(ctx, renewalTimeout)
	defer cancel()
	for ctx.Err() == nil {
		h, e := syscall.CreateFile(wideString(path), syscall.GENERIC_READ|0x0002, 0, nil, syscall.OPEN_EXISTING, flags, 0)
		if e == nil {
			return &renewalConn{os.NewFile(uintptr(h), path), h}, nil
		}
		if !errors.Is(e, syscall.Errno(231)) && !errors.Is(e, syscall.ERROR_FILE_NOT_FOUND) {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ErrUnavailable
		case <-time.After(15 * time.Millisecond):
		}
	}
	return nil, ErrUnavailable
}

func createRenewalPipe(path, sid string) (syscall.Handle, error) {
	api, err := loadWindowsLockAPI()
	if err != nil {
		return 0, err
	}
	var descriptor unsafe.Pointer
	// Interactive clients have data access only, never FILE_CREATE_PIPE_INSTANCE.
	acl := wideString("D:P(A;;GA;;;" + sid + ")(A;;0x12008b;;;AU)")
	ok, _, _ := api.convertSD.Call(uintptr(unsafe.Pointer(acl)), 1, uintptr(unsafe.Pointer(&descriptor)), 0)
	if ok == 0 || descriptor == nil {
		return 0, ErrUnavailable
	}
	defer func() { _, _ = syscall.LocalFree(syscall.Handle(uintptr(descriptor))) }()
	sa := syscall.SecurityAttributes{SecurityDescriptor: uintptr(descriptor)}
	sa.Length = uint32(unsafe.Sizeof(sa))
	const duplexFirst = 3 | 0x80000 | syscall.FILE_FLAG_OVERLAPPED
	const rejectRemote = 8
	result, _, err := renewalKernel.NewProc("CreateNamedPipeW").Call(uintptr(unsafe.Pointer(wideString(path))), duplexFirst, rejectRemote, 1, maxMessageBytes, maxMessageBytes, 0, uintptr(unsafe.Pointer(&sa)))
	if syscall.Handle(result) == syscall.InvalidHandle {
		return 0, err
	}
	return syscall.Handle(result), nil
}

// Connect before registering the handle with the Go runtime. Drain any
// cancelled OVERLAPPED before releasing its event and Go memory.
func awaitRenewalClient(ctx context.Context, h syscall.Handle) error {
	event, _, _ := renewalKernel.NewProc("CreateEventW").Call(0, 1, 0, 0)
	if event == 0 {
		return ErrUnavailable
	}
	defer func() { _ = syscall.CloseHandle(syscall.Handle(event)) }()
	op := &syscall.Overlapped{HEvent: syscall.Handle(event)}
	var pin runtime.Pinner
	pin.Pin(op)
	defer pin.Unpin()
	ok, _, e := renewalKernel.NewProc("ConnectNamedPipe").Call(uintptr(h), uintptr(unsafe.Pointer(op)))
	if ok != 0 || errors.Is(e, syscall.Errno(535)) {
		return nil
	}
	if !errors.Is(e, syscall.ERROR_IO_PENDING) {
		return ErrUnavailable
	}
	for {
		state, err := syscall.WaitForSingleObject(op.HEvent, 200)
		if err != nil || ctx.Err() != nil {
			_ = syscall.CancelIoEx(h, op)
			break
		}
		if state != syscall.WAIT_TIMEOUT {
			break
		}
	}
	var n uint32
	ok, _, _ = renewalKernel.NewProc("GetOverlappedResult").Call(uintptr(h), uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(&n)), 1)
	if ok == 0 || ctx.Err() != nil {
		return ErrUnavailable
	}
	return nil
}

func acceptRenewal(ctx context.Context, path, sid string) (*renewalConn, error) {
	h, err := createRenewalPipe(path, sid)
	if err != nil {
		return nil, err
	}
	if awaitRenewalClient(ctx, h) != nil {
		_ = syscall.CloseHandle(h)
		return nil, ErrUnavailable
	}
	return &renewalConn{os.NewFile(uintptr(h), path), h}, nil
}
