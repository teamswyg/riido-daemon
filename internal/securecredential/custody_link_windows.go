package securecredential

import (
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

func openExistingWindowsKey(req request, value, expected []byte) (result any, err error) {
	a, err := openCNG()
	if err != nil {
		return nil, err
	}
	defer a.release(a.provider, req.Operation, &result, &err)
	key, err := a.key("Riido.CLI.Installation.v1."+req.Key, true, false)
	if err != nil {
		return nil, err
	}
	defer a.release(key.handle, req.Operation, &result, &err)
	pub, err := key.public()
	if err != nil {
		return nil, err
	}
	return confirmWindowsIntent(req, value, expected, pub, key.signWithContext, time.Now)
}

func (k cngKey) signWithContext(description string, msg []byte) ([]byte, error) {
	label, err := syscall.UTF16FromString(description)
	if err != nil || k.set("Use Context", unsafe.Pointer(&label[0]), uintptr(len(label)*2)) != nil {
		return nil, ErrUnavailable
	}
	sig, err := k.signature(msg)
	runtime.KeepAlive(label)
	return sig, err
}
