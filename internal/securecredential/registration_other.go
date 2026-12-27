//go:build !windows

package securecredential

// VerifyWindowsRegistration requires the Windows machine registry.
func VerifyWindowsRegistration(string) error { return ErrUnavailable }
