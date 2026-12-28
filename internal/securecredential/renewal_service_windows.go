//go:build riido_windows_renewal

package securecredential

import (
	"net"
	"os"
	"syscall"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

type renewalHandler struct{ sid string }

// RunWindowsRenewalService is only linked into the isolated validation build.
// The service cannot run as LocalSystem, an interactive user or a shared account.
func RunWindowsRenewalService() error {
	self, err := os.Executable()
	if err != nil || installedWindowsImage(self, "riido-cli-auth-helper.exe") != nil {
		return ErrUnavailable
	}
	active, err := svc.IsWindowsService()
	if err != nil || !active {
		return ErrUnavailable
	}
	identity, _, _, err := windows.LookupSID("", `NT SERVICE\`+renewalService)
	if err != nil {
		return ErrUnavailable
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || !identity.Equals(user.User.Sid) {
		return ErrUnavailable
	}
	return svc.Run(renewalService, renewalHandler{identity.String()})
}

func renewalListener(path, sid string) (net.Listener, error) {
	// Authenticated users can read and write data, but cannot create pipe instances.
	return winio.ListenPipe(path, &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;" + sid + ")(A;;0x12008b;;;AU)",
	})
}

func (s renewalHandler) Execute(_ []string, changes <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	l, err := renewalListener(renewalEndpoint, s.sid)
	if err != nil {
		return false, 1
	}
	defer func() { _ = l.Close() }()
	ready := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	status <- ready
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			serveRenewalPeer(c, s.sid)
		}
	}()
	for {
		select {
		case <-done:
			return false, 1
		case change, ok := <-changes:
			if !ok || change.Cmd == svc.Stop || change.Cmd == svc.Shutdown {
				status <- svc.Status{State: svc.StopPending}
				return false, 0
			}
			if change.Cmd == svc.Interrogate {
				status <- ready
			}
		}
	}
}

func serveRenewalPeer(c net.Conn, serviceSID string) {
	defer func() { _ = c.Close() }()
	h, err := renewalPipeHandle(c)
	var pid uint32
	if err != nil || windows.GetNamedPipeClientProcessId(h, &pid) != nil || pid == 0 {
		return
	}
	// Keep the process handle open across the complete exchange. Its primary
	// token supplies the namespace. A client cannot supply a user SID.
	process, err := verifiedWindowsProcess(pid, "riido-cli-auth-helper.exe")
	if err != nil {
		return
	}
	defer func() { _ = syscall.CloseHandle(process) }()
	var token windows.Token
	if windows.OpenProcessToken(windows.Handle(process), windows.TOKEN_QUERY, &token) != nil {
		return
	}
	defer func() { _ = token.Close() }()
	user, err := token.GetTokenUser()
	if err != nil || windowsProcessAlive(process) != nil {
		return
	}
	sid := user.User.Sid.String()
	if sid == "" || sid == serviceSID {
		return
	}
	handleRenewal(c, sid)
}
