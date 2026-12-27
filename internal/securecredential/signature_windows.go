package securecredential

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

// The first two bytes distinguish a published registration from the former
// raw UTF-8 path. A NUL can never be part of a valid Windows directory.
func windowsImageRegistration(name string) (string, []byte, error) {
	record, err := registryBinary(syscall.HKEY_LOCAL_MACHINE, windowsCustodyInstall, "Directory")
	if err != nil {
		return "", nil, ErrUnavailable
	}
	var pin []byte
	if record[0] == 0 {
		const pathOffset = 2 + 2*sha256.Size
		if len(record) <= pathOffset || record[1] != 1 {
			return "", nil, ErrUnavailable
		}
		switch name {
		case "riido.exe":
			pin = record[2 : 2+sha256.Size]
		case "riido-cli-auth-helper.exe":
			pin = record[2+sha256.Size : pathOffset]
		default:
			return "", nil, ErrUnavailable
		}
		record = record[pathOffset:]
	} else {
		// Registration never mutates these former digest values. Only consult
		// them when the saved Directory itself is in the original path format.
		pin, err = registryBinary(syscall.HKEY_LOCAL_MACHINE, windowsCustodyInstall, name)
		if err != nil || len(pin) != sha256.Size {
			return "", nil, ErrUnavailable
		}
	}
	if !utf8.Valid(record) || bytes.IndexByte(record, 0) >= 0 || !filepath.IsAbs(string(record)) {
		return "", nil, ErrUnavailable
	}
	return string(record), pin, nil
}

// VerifyWindowsRegistration checks the active machine pins without launching
// the helper, reading a user slot or repeating Authenticode verification.
func VerifyWindowsRegistration(executable string) error {
	if err := installedWindowsImage(executable, "riido.exe"); err != nil {
		return err
	}
	const helper = "riido-cli-auth-helper.exe"
	return installedWindowsImage(filepath.Join(filepath.Dir(executable), helper), helper)
}

// Registration by an administrator pins the Authenticode-verified binaries
// as exact byte digests in HKLM. Read the 64-bit registry view on either ABI.
func installedWindowsImage(path, name string) error {
	if !strings.EqualFold(filepath.Base(path), name) || !filepath.IsAbs(path) {
		return ErrUnavailable
	}
	root, pin, err := windowsImageRegistration(name)
	if err != nil {
		return ErrUnavailable
	}
	expected := filepath.Join(root, name)
	if !strings.EqualFold(path, expected) {
		return ErrUnavailable
	}
	for p := path; ; p = filepath.Dir(p) {
		attr, err := syscall.GetFileAttributes(wideString(p))
		if err != nil || attr&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return ErrUnavailable
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	h, err := syscall.CreateFile(wideString(path), syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return ErrUnavailable
	}
	f := os.NewFile(uintptr(h), path)
	digest := sha256.New()
	_, readErr := io.Copy(digest, f)
	if closeErr := f.Close(); readErr != nil || closeErr != nil || !bytes.Equal(pin, digest.Sum(nil)) {
		return ErrUnavailable
	}
	return nil
}

func verifiedWindowsProcess(pid uint32, name string) (syscall.Handle, error) {
	h, err := syscall.OpenProcess(0x00101000, false, pid) // SYNCHRONIZE | PROCESS_QUERY_LIMITED_INFORMATION
	if err != nil {
		return 0, ErrUnavailable
	}
	var path [32768]uint16
	n := uint32(len(path))
	ok, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("QueryFullProcessImageNameW").Call(uintptr(h), 0, uintptr(unsafe.Pointer(&path[0])), uintptr(unsafe.Pointer(&n)))
	if ok == 0 || n == 0 || n >= uint32(len(path)) || installedWindowsImage(syscall.UTF16ToString(path[:n]), name) != nil {
		_ = syscall.CloseHandle(h)
		return 0, ErrUnavailable
	}
	return h, nil
}

func verifyHelper(ctx context.Context, path string) error {
	if ctx.Err() != nil {
		return ErrUnavailable
	}
	return installedWindowsImage(path, "riido-cli-auth-helper.exe")
}

func verifyHelperProcess(ctx context.Context, pid int) error {
	if ctx.Err() != nil || pid <= 0 {
		return ErrUnavailable
	}
	h, err := verifiedWindowsProcess(uint32(pid), "riido-cli-auth-helper.exe")
	if err != nil {
		return err
	}
	aliveErr := windowsProcessAlive(h)
	if err := syscall.CloseHandle(h); err != nil {
		return ErrUnavailable
	}
	return aliveErr
}

func windowsProcessAlive(h syscall.Handle) error {
	state, err := syscall.WaitForSingleObject(h, 0)
	if err != nil || state != uint32(syscall.WAIT_TIMEOUT) {
		return ErrUnavailable
	}
	return nil
}

// Anonymous Go stdio pipes are kernel named pipes. Require both original
// private endpoints to belong to the same verified CLI before reading input.
func verifiedWindowsCaller() (syscall.Handle, error) {
	self, err := os.Executable()
	if err != nil {
		return 0, ErrUnavailable
	}
	if installedWindowsImage(self, "riido-cli-auth-helper.exe") != nil {
		return 0, ErrUnavailable
	}
	writer, err := windowsPrivatePipeParent()
	if err != nil {
		return 0, err
	}
	h, err := verifiedWindowsProcess(writer, "riido.exe")
	if err != nil {
		return 0, err
	}
	if windowsProcessAlive(h) != nil {
		_ = syscall.CloseHandle(h)
		return 0, ErrUnavailable
	}
	return h, nil
}

func windowsPrivatePipeParent() (uint32, error) {
	kernel := syscall.NewLazyDLL("kernel32.dll")
	var writer, reader uint32
	a, _, _ := kernel.NewProc("GetNamedPipeClientProcessId").Call(os.Stdin.Fd(), uintptr(unsafe.Pointer(&writer)))
	b, _, _ := kernel.NewProc("GetNamedPipeServerProcessId").Call(os.Stdout.Fd(), uintptr(unsafe.Pointer(&reader)))
	if a == 0 || b == 0 || writer == 0 || reader != writer || int(writer) != os.Getppid() {
		return 0, ErrUnavailable
	}
	return writer, nil
}
