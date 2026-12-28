//go:build !riido_windows_renewal

package main

import "os"

func runService() error { return os.ErrPermission }
