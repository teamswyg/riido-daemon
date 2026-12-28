//go:build windows && riido_windows_renewal

package userauth

// Validation pair only. Ordinary release builds do not negotiate on Windows.
const windowsRenewalPreview = true
