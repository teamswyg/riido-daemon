package securecredential

import (
	"bytes"
	"encoding/base64"
	"syscall"
	"unsafe"
)

type dataBlob struct {
	size uint32
	data *byte
}

// DPAPI protects only the access item for this Windows login. Each slot has separate entropy.
func protectAccessItem(slot string, raw []byte, opening bool) (result []byte, err error) {
	if len(raw) == 0 || len(raw) > maxMessageBytes {
		return nil, ErrUnavailable
	}
	dll, err := custodySystemDLL("crypt32.dll")
	if err != nil {
		return nil, err
	}
	entropy := []byte("riido-cli-access.v1/" + slot)
	input := dataBlob{uint32(len(raw)), &raw[0]}
	salt := dataBlob{uint32(len(entropy)), &entropy[0]}
	var out dataBlob
	name := "CryptProtectData"
	if opening {
		name = "CryptUnprotectData"
	}
	proc := dll.NewProc(name)
	if proc.Find() != nil {
		return nil, ErrUnavailable
	}
	// CRYPTPROTECT_UI_FORBIDDEN applies to both operations.
	ok, _, _ := proc.Call(uintptr(unsafe.Pointer(&input)), 0, uintptr(unsafe.Pointer(&salt)), 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	if ok == 0 || out.data == nil {
		return nil, ErrUnavailable
	}
	defer func() {
		if h, freeErr := syscall.LocalFree(syscall.Handle(unsafe.Pointer(out.data))); h != 0 || freeErr != nil {
			clear(result)
			result, err = nil, ErrUnavailable
		}
	}()
	if out.size == 0 || out.size > maxMessageBytes {
		return nil, ErrUnavailable
	}
	data := unsafe.Slice(out.data, int(out.size))
	defer clear(data)
	return bytes.Clone(data), nil
}

func windowsCachedAccess(req request, value []byte) (any, error) {
	slot := "access-" + req.Key
	switch req.Operation {
	case "access-load":
		blob, err := readWindowsSlot(slot)
		if err != nil {
			return nil, err
		}
		raw, err := protectAccessItem(slot, blob, true)
		if err != nil {
			return nil, err
		}
		defer clear(raw)
		if !validCachedAccess(raw) {
			return nil, ErrUnavailable
		}
		return map[string]any{"present": true, "value": base64.StdEncoding.EncodeToString(raw)}, nil
	case "access-save":
		if !validCachedAccess(value) {
			return nil, ErrUnavailable
		}
		sealed, err := protectAccessItem(slot, value, false)
		if err != nil {
			return nil, err
		}
		return map[string]bool{"present": true}, setRegistryBinary(slot, sealed)
	case "access-delete":
		return map[string]bool{"present": false}, setRegistryBinary(slot, nil)
	}
	return nil, ErrUnavailable
}
