package securecredential

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"math/big"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	cngSilent        = 0x40
	cngSilentContext = 0x80090022
	cngUserCancelled = 0x80090036 // NTE_USER_CANCELLED
	cngMissing       = 0x80090016
	cngOAEP          = 4
)

type cngAPI struct {
	provider uintptr
	dll      *syscall.LazyDLL
}

func wideString(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func custodySystemDLL(name string) (*syscall.LazyDLL, error) {
	buf := make([]uint16, 32768)
	n, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || n >= uintptr(len(buf)) {
		return nil, ErrUnavailable
	}
	return syscall.NewLazyDLL(filepath.Join(syscall.UTF16ToString(buf[:n]), name)), nil
}

func openCNG() (*cngAPI, error) {
	dll, err := custodySystemDLL("ncrypt.dll")
	if err != nil {
		return nil, err
	}
	api := &cngAPI{dll: dll}
	if err := api.dll.Load(); err != nil {
		return nil, ErrUnavailable
	}
	s, _, _ := api.dll.NewProc("NCryptOpenStorageProvider").Call(uintptr(unsafe.Pointer(&api.provider)), uintptr(unsafe.Pointer(wideString("Microsoft Software Key Storage Provider"))), 0)
	if s != 0 {
		return nil, ErrUnavailable
	}
	return api, nil
}

func (a *cngAPI) free(h uintptr) bool {
	if h == 0 {
		return true
	}
	status, _, _ := a.dll.NewProc("NCryptFreeObject").Call(h)
	return status == 0
}

func (a *cngAPI) release(h uintptr, operation string, data *any, err *error) {
	if !a.free(h) {
		windowsCleanupFailure(operation, data, err)
	}
}

type cngKey struct {
	api    *cngAPI
	handle uintptr
}

func (k cngKey) set(name string, data unsafe.Pointer, size uintptr) error {
	r, _, _ := k.api.dll.NewProc("NCryptSetProperty").Call(k.handle, uintptr(unsafe.Pointer(wideString(name))), uintptr(data), size, cngSilent)
	if r != 0 {
		return ErrUnavailable
	}
	return nil
}

func (k cngKey) property(name string) ([]byte, error) {
	var size uint32
	buf := make([]byte, 4096)
	r, _, _ := k.api.dll.NewProc("NCryptGetProperty").Call(k.handle, uintptr(unsafe.Pointer(wideString(name))), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&size)), cngSilent)
	if r != 0 || size > uint32(len(buf)) {
		return nil, ErrUnavailable
	}
	return buf[:size], nil
}

type cngUI struct {
	Version, Flags               uint32
	Title, Friendly, Description *uint16
}

func (k cngKey) policy(sign bool) error {
	b, err := k.property("UI Policy")
	if err != nil || len(b) < int(unsafe.Sizeof(cngUI{})) || binary.LittleEndian.Uint32(b) != 1 || binary.LittleEndian.Uint32(b[4:]) != 3 {
		return ErrUnavailable
	}
	usage, length := uint32(1), uint32(3072)
	if sign {
		usage, length = 2, 256
	}
	for prop, want := range map[string]uint32{"Export Policy": 0, "Key Usage": usage, "Length": length} {
		val, err := k.property(prop)
		if err != nil || len(val) != 4 || binary.LittleEndian.Uint32(val) != want {
			return ErrUnavailable
		}
	}
	return nil
}

func (a *cngAPI) key(name string, sign, create bool) (cngKey, error) {
	k := cngKey{api: a}
	r, _, _ := a.dll.NewProc("NCryptOpenKey").Call(a.provider, uintptr(unsafe.Pointer(&k.handle)), uintptr(unsafe.Pointer(wideString(name))), 0, cngSilent)
	if uint32(r) == cngMissing && create {
		alg, title, usage := "RSA", "Riido CLI credential access", uint32(1)
		if sign {
			alg, title, usage = "ECDSA_P256", "Riido CLI installation signature", 2
		}
		r, _, _ = a.dll.NewProc("NCryptCreatePersistedKey").Call(a.provider, uintptr(unsafe.Pointer(&k.handle)), uintptr(unsafe.Pointer(wideString(alg))), uintptr(unsafe.Pointer(wideString(name))), 0, 0)
		if r != 0 {
			return cngKey{}, windowsProviderError(uint32(r))
		}
		var export uint32
		policy := cngUI{Version: 1, Flags: 3, Friendly: wideString(title)}
		length := uint32(3072)
		if k.set("Export Policy", unsafe.Pointer(&export), 4) != nil || k.set("Key Usage", unsafe.Pointer(&usage), 4) != nil || (!sign && k.set("Length", unsafe.Pointer(&length), 4) != nil) || k.set("UI Policy", unsafe.Pointer(&policy), unsafe.Sizeof(policy)) != nil {
			a.free(k.handle)
			return cngKey{}, ErrUnavailable
		}
		r, _, _ = a.dll.NewProc("NCryptFinalizeKey").Call(k.handle, 0)
		runtime.KeepAlive(policy)
		if r != 0 {
			a.free(k.handle)
			return cngKey{}, windowsProviderError(uint32(r))
		}
	}
	if r != 0 {
		return cngKey{}, ErrUnavailable
	}
	if err := k.policy(sign); err != nil {
		a.free(k.handle)
		return cngKey{}, err
	}
	return k, nil
}

func (k cngKey) public() (InstallationPublicKey, error) {
	var raw [72]byte
	var size uint32
	r, _, _ := k.api.dll.NewProc("NCryptExportKey").Call(k.handle, 0, uintptr(unsafe.Pointer(wideString("ECCPUBLICBLOB"))), 0, uintptr(unsafe.Pointer(&raw[0])), uintptr(len(raw)), uintptr(unsafe.Pointer(&size)), cngSilent)
	if r != 0 || size != 72 || binary.LittleEndian.Uint32(raw[:]) != 0x31534345 || binary.LittleEndian.Uint32(raw[4:]) != 32 {
		return InstallationPublicKey{}, ErrUnavailable
	}
	point := append([]byte{4}, raw[8:]...)
	hash := sha256.Sum256(point)
	p := InstallationPublicKey{Algorithm: InstallationKeyAlgorithm, PublicKey: base64.RawURLEncoding.EncodeToString(point), KeyFingerprint: hex.EncodeToString(hash[:])}
	_, err := p.publicKey()
	return p, err
}

// Preserve only explicit cancellation. Other provider details stay local.
func windowsProviderError(status uint32) error {
	if status == cngUserCancelled {
		return ErrCancelled
	}
	return ErrUnavailable
}

// Never prompt unless the silent probe was denied for the expected reason.
// The caller must also verify a second silent denial before releasing output.
func confirmWindowsOperation(invoke func(uintptr) uint32) error {
	if invoke(cngSilent) != cngSilentContext {
		return ErrUnavailable
	}
	if status := invoke(0); status != 0 {
		return windowsProviderError(status)
	}
	return nil
}

// The actual private operation must be refused when silent. Unknown provider
// failures and providers that silently return private-key output are rejected.
func (k cngKey) signature(message []byte) ([]byte, error) {
	digest := sha256.Sum256(message)
	var raw [64]byte
	var size uint32
	sign := func(flags uintptr) uint32 {
		r, _, _ := k.api.dll.NewProc("NCryptSignHash").Call(k.handle, 0, uintptr(unsafe.Pointer(&digest[0])), 32, uintptr(unsafe.Pointer(&raw[0])), 64, uintptr(unsafe.Pointer(&size)), flags)
		return uint32(r)
	}
	if err := confirmWindowsOperation(sign); err != nil {
		return nil, err
	}
	if size != 64 {
		return nil, ErrUnavailable
	}
	der, err := asn1.Marshal(struct{ R, S *big.Int }{new(big.Int).SetBytes(raw[:32]), new(big.Int).SetBytes(raw[32:])})
	if err != nil || sign(cngSilent) != cngSilentContext {
		return nil, ErrUnavailable
	}
	return der, nil
}

type oaepInfo struct {
	Hash  *uint16
	Label *byte
	Size  uint32
}

func (k cngKey) rsa(input []byte, decrypt bool) ([]byte, error) {
	if len(input) == 0 {
		return nil, ErrUnavailable
	}
	pad := oaepInfo{Hash: wideString("SHA256")}
	op := "NCryptEncrypt"
	if decrypt {
		op = "NCryptDecrypt"
	}
	var size uint32
	var result [384]byte
	defer clear(result[:])
	invoke := func(flags uintptr) uint32 {
		r, _, _ := k.api.dll.NewProc(op).Call(k.handle, uintptr(unsafe.Pointer(&input[0])), uintptr(len(input)), uintptr(unsafe.Pointer(&pad)), uintptr(unsafe.Pointer(&result[0])), 384, uintptr(unsafe.Pointer(&size)), flags|cngOAEP)
		runtime.KeepAlive(pad)
		return uint32(r)
	}
	if decrypt {
		if err := confirmWindowsOperation(invoke); err != nil {
			return nil, err
		}
		if size != 32 {
			return nil, ErrUnavailable
		}
		cleartext := bytes.Clone(result[:size])
		if invoke(cngSilent) != cngSilentContext {
			clear(cleartext)
			return nil, ErrUnavailable
		}
		return cleartext, nil
	}
	if invoke(cngSilent) != 0 || size != 384 {
		return nil, ErrUnavailable
	}
	return bytes.Clone(result[:size]), nil
}

func (k cngKey) confirm() error {
	var challenge [32]byte
	if _, err := rand.Read(challenge[:]); err != nil {
		return err
	}
	wrapped, err := k.rsa(challenge[:], false)
	if err != nil {
		return err
	}
	out, err := k.rsa(wrapped, true)
	defer clear(out)
	if err != nil {
		return err
	}
	if !bytes.Equal(challenge[:], out) {
		return ErrUnavailable
	}
	return nil
}
