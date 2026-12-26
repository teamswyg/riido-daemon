//go:build windows

package securecredential

import (
	"errors"
	"syscall"
	"unsafe"
)

const (
	windowsCustodyData    = `Software\Classes\Local Settings\Software\Riido\CLI Custody\v1`
	windowsCustodyInstall = `SOFTWARE\Riido\CLI Custody\v1`
)

func registryBinary(root syscall.Handle, path, name string) ([]byte, error) {
	var key syscall.Handle
	err := syscall.RegOpenKeyEx(root, wideString(path), 0, 0x0101, &key) // KEY_QUERY_VALUE | KEY_WOW64_64KEY
	if err != nil {
		return nil, err
	}
	// Read the type, size and payload in one query so activation between a
	// size probe and data read cannot transiently break the previous release.
	b := make([]byte, maxMessageBytes)
	size := uint32(len(b))
	var kind uint32
	err = syscall.RegQueryValueEx(key, wideString(name), nil, &kind, &b[0], &size)
	if closeErr := syscall.RegCloseKey(key); closeErr != nil {
		return nil, ErrUnavailable
	}
	if err != nil {
		return nil, err
	}
	if kind != syscall.REG_BINARY || size == 0 || size > uint32(len(b)) {
		return nil, ErrUnavailable
	}
	return b[:size], nil
}

func setRegistryBinary(name string, data []byte) error {
	var key syscall.Handle
	security, err := custodySystemDLL("advapi32.dll")
	if err != nil || security.Load() != nil {
		return ErrUnavailable
	}
	var disposition uint32
	r, _, _ := security.NewProc("RegCreateKeyExW").Call(syscall.HKEY_CURRENT_USER, uintptr(unsafe.Pointer(wideString(windowsCustodyData))), 0, 0, 0, 0x0102, 0, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&disposition)))
	if r != 0 {
		return ErrUnavailable
	}
	// This one-shot helper exits after the response. Do not make the caller
	// repeat an already committed registry change on a handle cleanup error.
	defer func() { _ = syscall.RegCloseKey(key) }()
	if data == nil {
		r, _, _ = security.NewProc("RegDeleteValueW").Call(uintptr(key), uintptr(unsafe.Pointer(wideString(name))))
		if r == uintptr(syscall.ERROR_FILE_NOT_FOUND) {
			return nil
		}
	} else {
		if len(data) == 0 || len(data) > maxMessageBytes {
			return ErrUnavailable
		}
		r, _, _ = security.NewProc("RegSetValueExW").Call(uintptr(key), uintptr(unsafe.Pointer(wideString(name))), 0, syscall.REG_BINARY, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	}
	if r != 0 {
		return ErrUnavailable
	}
	return nil
}

func readWindowsSlot(name string) ([]byte, error) {
	b, err := registryBinary(syscall.HKEY_CURRENT_USER, windowsCustodyData, name)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) || errors.Is(err, syscall.ERROR_PATH_NOT_FOUND) {
		return nil, ErrNotFound
	}
	return b, err
}
