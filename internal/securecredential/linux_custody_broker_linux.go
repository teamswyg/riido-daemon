package securecredential

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

// systemd accepts one Unix connection per service instance. SO_PEERPIDFD pins
// its original process rather than looking up a numeric PID after a prompt.
type custodyPeer struct {
	trustedCLI os.FileInfo
	uid        uint32
	pid        int32
	pidfd      int
	start      string
}

func (p custodyPeer) alive() bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/self/fdinfo/%d", p.pidfd))
	if err != nil {
		return false
	}
	return strings.Contains("\n"+string(b), "\nPid:\t"+strconv.Itoa(int(p.pid))+"\n")
}

func linuxPeer(fd int) (custodyPeer, error) {
	cred, err := syscall.GetsockoptUcred(fd, syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	if err != nil || cred.Uid == 0 || cred.Pid <= 0 {
		return custodyPeer{}, ErrUnavailable
	}
	const soPeerPIDFD = 77 // Linux uapi asm-generic/socket.h, kernel 6.5+
	var pidfd int32
	size := uint32(4)
	_, _, errno := syscall.Syscall6(syscall.SYS_GETSOCKOPT, uintptr(fd), syscall.SOL_SOCKET, soPeerPIDFD, uintptr(unsafe.Pointer(&pidfd)), uintptr(unsafe.Pointer(&size)), 0)
	if errno != 0 {
		return custodyPeer{}, ErrUnavailable
	}
	p := custodyPeer{pidfd: int(pidfd), uid: cred.Uid, pid: cred.Pid}
	syscall.CloseOnExec(p.pidfd)
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", p.pid))
	i := bytes.LastIndexByte(b, ')')
	if err == nil && i >= 0 {
		fields := strings.Fields(string(b[i+1:]))
		if len(fields) > 19 {
			if _, err := strconv.ParseUint(fields[19], 10, 64); err == nil && p.alive() {
				p.start = fields[19]
				return p, nil
			}
		}
	}
	syscall.Close(p.pidfd)
	return custodyPeer{}, ErrUnavailable
}

// The administrator installs the CLI from the same verified archive as the
// socket worker. Only that static, root-owned image is admitted to the vault.
func linuxTrustedCLI(path string) (os.FileInfo, error) {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		i, err := os.Lstat(dir)
		if err != nil || !i.IsDir() || i.Mode().Perm()&0o22 != 0 || i.Sys().(*syscall.Stat_t).Uid != 0 {
			return nil, ErrUnavailable
		}
		if dir == "/" {
			break
		}
	}
	i, err := os.Lstat(path)
	if err != nil || !i.Mode().IsRegular() || i.Mode().Perm()&0o22 != 0 || i.Sys().(*syscall.Stat_t).Uid != 0 {
		return nil, ErrUnavailable
	}
	image, err := elf.Open(path)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer image.Close()
	for _, p := range image.Progs {
		if p.Type == elf.PT_INTERP {
			return nil, ErrUnavailable
		}
	}
	return i, nil
}

func peerAwaiting(fd int, p custodyPeer) bool {
	if !p.alive() || p.trustedCLI == nil {
		return false
	}
	exe, err := os.Stat(fmt.Sprintf("/proc/%d/exe", p.pid))
	if err != nil || !os.SameFile(exe, p.trustedCLI) {
		return false
	}
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", p.pid))
	if err != nil || !strings.Contains("\n"+string(status), "\nTracerPid:\t0\n") {
		return false
	}
	var one [1]byte
	_, _, err = syscall.Recvfrom(fd, one[:], syscall.MSG_PEEK|syscall.MSG_DONTWAIT)
	return errors.Is(err, syscall.EAGAIN)
}

func ServeLinuxCustody() error {
	if os.Geteuid() != 0 {
		return ErrUnavailable
	}
	const dir = "/var/lib/riido-cli-custody"
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 || info.Sys().(*syscall.Stat_t).Uid != 0 {
		return ErrUnavailable
	}
	const fd = 0
	peer, err := linuxPeer(fd)
	if err != nil {
		return ErrUnavailable
	}
	defer syscall.Close(peer.pidfd)
	exe, err := os.Stat(fmt.Sprintf("/proc/%d/exe", peer.pid))
	if err != nil {
		return ErrUnavailable
	}
	for _, path := range []string{"/usr/libexec/riido-cli/riido", "/usr/libexec/riido-cli/staging/riido"} {
		if info, err := linuxTrustedCLI(path); err == nil && os.SameFile(info, exe) {
			peer.trustedCLI = info
			break
		}
	}
	if peer.trustedCLI == nil {
		return ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), helperTimeout)
	defer cancel()
	input, err := readCustodyFrame(os.Stdin)
	if err != nil {
		return err
	}
	defer clear(input)
	resp := handleLinuxRequest(ctx, peer, fd, dir, input)
	return writeCustodyFrame(os.Stdout, resp)
}

func linuxResponse(ok bool, data any, code string) []byte {
	wire := map[string]any{"version": 1, "ok": ok}
	if ok {
		wire["data"] = data
	} else {
		wire["error"] = map[string]string{"code": code, "message": code}
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		return []byte(`{"version":1,"ok":false,"error":{"code":"UNAVAILABLE","message":"UNAVAILABLE"}}`)
	}
	return raw
}

func handleLinuxRequest(ctx context.Context, peer custodyPeer, fd int, dir string, raw []byte) []byte {
	fields, err := installationObject(raw, "version", "operation", "key", "interactive", "value")
	var req request
	if err != nil || len(fields) < 4 || json.Unmarshal(raw, &req) != nil || req.Version != 1 || fields["interactive"] == nil {
		return linuxResponse(false, nil, "INVALID_REQUEST")
	}
	if _, err := installationHash(req.Key); err != nil {
		return linuxResponse(false, nil, "INVALID_REQUEST")
	}
	value, err := base64.StdEncoding.Strict().DecodeString(req.Value)
	defer clear(value)
	if err != nil || base64.StdEncoding.EncodeToString(value) != req.Value || len(value) > maxValueBytes {
		return linuxResponse(false, nil, "INVALID_REQUEST")
	}
	switch req.Operation {
	case "status", "load", "delete", "confirm", "access-load", "access-delete":
		if len(value) != 0 {
			return linuxResponse(false, nil, "INVALID_REQUEST")
		}
	case "save", "installation-key", "installation-proof", "access-save":
		if len(value) == 0 {
			return linuxResponse(false, nil, "INVALID_REQUEST")
		}
	default:
		return linuxResponse(false, nil, "INVALID_REQUEST")
	}
	if !peerAwaiting(fd, peer) {
		return linuxResponse(false, nil, "CANCELLED")
	}
	name := fmt.Sprintf("u%d-%s", peer.uid, req.Key)
	state := linuxCustodyState{dir: dir}
	// Presence-only status must never allocate a lock file for an arbitrary,
	// unauthenticated slot. Atomic replacement makes a lock-free stat sufficient.
	if req.Operation == "status" {
		data, err := state.perform(ctx, name, req, value)
		if err != nil {
			return linuxResponse(false, nil, "UNAVAILABLE")
		}
		return linuxResponse(true, data, "")
	}
	if isAccessOperation(req.Operation) {
		data, err := state.perform(ctx, name, req, value)
		if errors.Is(err, os.ErrNotExist) {
			return linuxResponse(false, nil, "NOT_FOUND")
		}
		if err != nil {
			return linuxResponse(false, nil, "UNAVAILABLE")
		}
		return linuxResponse(true, data, "")
	}
	if !req.Interactive {
		return linuxResponse(false, nil, "INTERACTION_REQUIRED")
	}
	action := "io.riido.cli.custody"
	if req.Operation == "installation-proof" {
		proof, err := nativeInstallationProof(req.Key, value)
		if err != nil {
			return linuxResponse(false, nil, "INVALID_REQUEST")
		}
		switch proof.Scope {
		case "comment:write":
			action += ".comment-write"
		case "agent:execute":
			action += ".agent-execute"
		case "notification:manage":
			action += ".notification-manage"
		case "document:manage":
			action += ".document-manage"
		case "meeting:schedule":
			action += ".meeting-schedule"
		case "project:manage":
			action += ".project-manage"
		case "meeting:edit":
			action += ".meeting-edit"
		case "meeting:organize":
			action += ".meeting-organize"
		case "meeting:trash":
			action += ".meeting-trash"
		case "reaction:write":
			action += ".reaction-write"
		case "planning:manage":
			action += ".planning-manage"
		case "work:materials":
			action += ".work-materials"
		case "work:relations":
			action += ".work-relations"
		case "work:hierarchy":
			action += ".work-hierarchy"
		case "work:dates":
			action += ".work-dates"
		case "work:manage":
			action += ".work-manage"
		case "comment:manage":
			action += ".comment-manage"
		case "work:write":
			action += ".work-write"
		case "session:write":
			action += ".session-write"
		default:
			action += ".read"
		}
	}
	subject := fmt.Sprintf("%d,%s,%d", peer.pid, peer.start, peer.uid)
	if err := exec.CommandContext(ctx, "/usr/bin/pkcheck", "--action-id", action, "--process", subject, "--allow-user-interaction").Run(); err != nil {
		return linuxResponse(false, nil, "INTERACTION_REQUIRED")
	}
	digest := sha256.Sum256([]byte(name))
	lock := Store{LockDir: filepath.Join(dir, "locks"), Key: hex.EncodeToString(digest[:])}
	unlock, err := lock.Lock(ctx)
	if err != nil {
		return linuxResponse(false, nil, "UNAVAILABLE")
	}
	defer unlock()
	if !peerAwaiting(fd, peer) {
		return linuxResponse(false, nil, "CANCELLED")
	}
	data, err := state.perform(ctx, name, req, value)
	if errors.Is(err, os.ErrNotExist) {
		return linuxResponse(false, nil, "NOT_FOUND")
	}
	if err != nil {
		return linuxResponse(false, nil, "UNAVAILABLE")
	}
	return linuxResponse(true, data, "")
}
