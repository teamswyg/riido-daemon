package detectutil

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// WinGet records the portable install directory even when it cannot create a
// command link. The package directory may have been chosen by the user.
const claudeWinGetKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\Anthropic.ClaudeCode_Microsoft.Winget.Source_8wekyb3d8bbwe`

func registeredWinGetExecutable(name string) string {
	if !strings.EqualFold(name, "claude") && !strings.EqualFold(name, "claude.exe") {
		return ""
	}
	for _, root := range []syscall.Handle{syscall.HKEY_CURRENT_USER, syscall.HKEY_LOCAL_MACHINE} {
		dir := winGetInstallLocation(root, claudeWinGetKey)
		if filepath.IsAbs(dir) {
			exe := filepath.Join(dir, "claude.exe")
			if isExecutableFile(exe) {
				return exe
			}
		}
	}
	return ""
}

func winGetInstallLocation(root syscall.Handle, subkey string) string {
	path, err := syscall.UTF16PtrFromString(subkey)
	if err != nil {
		return ""
	}
	var key syscall.Handle
	if syscall.RegOpenKeyEx(root, path, 0, syscall.KEY_QUERY_VALUE|syscall.KEY_WOW64_64KEY, &key) != nil {
		return ""
	}
	defer syscall.RegCloseKey(key)
	name, _ := syscall.UTF16PtrFromString("InstallLocation")
	// Query directly into aligned UTF-16 storage. The Windows path limit is
	// 32,767 characters plus its terminator.
	units := make([]uint16, 32768)
	size := uint32(len(units) * 2)
	var kind uint32
	if err := syscall.RegQueryValueEx(key, name, nil, &kind, (*byte)(unsafe.Pointer(&units[0])), &size); err != nil || kind != syscall.REG_SZ || size < 4 || size%2 != 0 || size > uint32(len(units)*2) {
		return ""
	}
	units = units[:size/2]
	if units[len(units)-1] != 0 {
		return ""
	}
	return syscall.UTF16ToString(units)
}
