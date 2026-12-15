//go:build !windows

package detectutil

func registeredWinGetExecutable(string) string { return "" }
