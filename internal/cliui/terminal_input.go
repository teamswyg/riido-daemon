//go:build darwin || linux || freebsd || netbsd || openbsd

package cliui

import (
	"os"
	"syscall"
	"unsafe"
)

// A job attached to a tty can still be in its shell's background process group.
func ForegroundTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	var foreground int32
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(syscall.TIOCGPGRP), uintptr(unsafe.Pointer(&foreground)))
	return errno == 0 && int(foreground) == syscall.Getpgrp()
}
