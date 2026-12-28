//go:build !riido_windows_renewal

package securecredential

func windowsRenewalRequest(request, []byte) (any, error) {
	return nil, ErrUnavailable
}
