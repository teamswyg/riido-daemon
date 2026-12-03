//go:build !(darwin || linux || freebsd || netbsd || openbsd || windows)

package cliui

import "os"

func ForegroundTerminal(f *os.File) bool { return false }
