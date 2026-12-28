//go:build riido_windows_renewal

package securecredential

import (
	"context"
	"os"
	"syscall"
	"unsafe"
)

const (
	renewalOwnProcess  = 0x10
	renewalStopped     = 1
	renewalStopPending = 3
	renewalRunning     = 4
)

type renewalServiceStatus struct {
	kind, state, accept, exit, specific, checkpoint, hint uint32
}

func renewalCurrentSID() (string, error) {
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return "", ErrUnavailable
	}
	defer token.Close()
	return renewalTokenSID(token)
}

func renewalTokenSID(token syscall.Token) (string, error) {
	user, err := token.GetTokenUser()
	if err != nil {
		return "", ErrUnavailable
	}
	sid, err := user.User.Sid.String()
	if err != nil || sid == "" {
		return "", ErrUnavailable
	}
	return sid, nil
}

// Query status only. A client cannot start or install a service.
func serviceOwnsPipe(c *renewalConn) bool {
	pid := peerPID(c, "GetNamedPipeServerProcessId")
	api, err := custodySystemDLL("advapi32.dll")
	if pid == 0 || err != nil || api.Load() != nil {
		return false
	}
	manager, _, _ := api.NewProc("OpenSCManagerW").Call(0, 0, 1)
	if manager == 0 {
		return false
	}
	closeHandle := api.NewProc("CloseServiceHandle")
	defer func() { _, _, _ = closeHandle.Call(manager) }()
	service, _, _ := api.NewProc("OpenServiceW").Call(manager, uintptr(unsafe.Pointer(wideString(renewalService))), 4)
	if service == 0 {
		return false
	}
	defer func() { _, _, _ = closeHandle.Call(service) }()
	var result struct {
		status     renewalServiceStatus
		pid, flags uint32
	}
	var required uint32
	ok, _, _ := api.NewProc("QueryServiceStatusEx").Call(service, 0, uintptr(unsafe.Pointer(&result)), unsafe.Sizeof(result), uintptr(unsafe.Pointer(&required)))
	return ok != 0 && result.status.kind == renewalOwnProcess && result.status.state == renewalRunning && result.pid == pid
}

// RunWindowsRenewalService is linked only into validation builds. Require
// both the dedicated virtual service account and a real SCM dispatcher.
func RunWindowsRenewalService() error {
	self, err := os.Executable()
	if err != nil || installedWindowsImage(self, "riido-cli-auth-helper.exe") != nil {
		return ErrUnavailable
	}
	identity, _, _, err := syscall.LookupSID("", `NT SERVICE\`+renewalService)
	if err != nil {
		return ErrUnavailable
	}
	want, err := identity.String()
	if err != nil {
		return ErrUnavailable
	}
	sid, err := renewalCurrentSID()
	if err != nil || sid != want {
		return ErrUnavailable
	}
	api, err := custodySystemDLL("advapi32.dll")
	if err != nil || api.Load() != nil {
		return ErrUnavailable
	}
	var table [2]struct {
		name *uint16
		main uintptr
	}
	table[0].name = wideString(renewalService)
	table[0].main = syscall.NewCallback(func(_, _ uintptr) uintptr {
		runRenewalDispatcher(api, sid)
		return 0
	})
	ok, _, _ := api.NewProc("StartServiceCtrlDispatcherW").Call(uintptr(unsafe.Pointer(&table[0])))
	if ok == 0 {
		return ErrUnavailable
	}
	return nil
}

func runRenewalDispatcher(api *syscall.LazyDLL, sid string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	control := syscall.NewCallback(func(command, _, _, _ uintptr) uintptr {
		switch command {
		case 1, 5:
			cancel() // stop, shutdown
		case 4: // interrogate
		default:
			return 120
		}
		return 0
	})
	h, _, _ := api.NewProc("RegisterServiceCtrlHandlerExW").Call(uintptr(unsafe.Pointer(wideString(renewalService))), control, 0)
	if h == 0 {
		return
	}
	report := func(status renewalServiceStatus) bool {
		status.kind = renewalOwnProcess
		ok, _, _ := api.NewProc("SetServiceStatus").Call(h, uintptr(unsafe.Pointer(&status)))
		return ok != 0
	}
	if !report(renewalServiceStatus{state: renewalRunning, accept: 1 | 4}) {
		return
	}
	for ctx.Err() == nil {
		c, e := acceptRenewal(ctx, renewalEndpoint, sid)
		if e != nil {
			if ctx.Err() == nil {
				report(renewalServiceStatus{state: renewalStopped, exit: 1})
				return
			}
			break
		}
		serveRenewalPeer(c, sid)
	}
	report(renewalServiceStatus{state: renewalStopPending, checkpoint: 1, hint: 1000})
	report(renewalServiceStatus{state: renewalStopped})
}

func serveRenewalPeer(c *renewalConn, serviceSID string) {
	defer func() { _ = c.Close() }()
	pid := peerPID(c, "GetNamedPipeClientProcessId")
	if pid == 0 {
		return
	}
	// Keep the process handle open across the complete exchange. Its primary
	// token supplies the namespace. A client cannot supply a user SID.
	process, err := verifiedWindowsProcess(pid, "riido-cli-auth-helper.exe")
	if err != nil {
		return
	}
	defer func() { _ = syscall.CloseHandle(process) }()
	var token syscall.Token
	if syscall.OpenProcessToken(process, syscall.TOKEN_QUERY, &token) != nil {
		return
	}
	defer token.Close()
	sid, err := renewalTokenSID(token)
	if err != nil || sid == serviceSID || windowsProcessAlive(process) != nil {
		return
	}
	handleRenewal(c, sid)
}
