package securecredential

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"unsafe"
)

func TestWindowsCustodyPrivatePipeIdentity(t *testing.T) {
	if os.Getenv("RIIDO_TEST_CUSTODY_PIPE") == "1" {
		pid, err := windowsPrivatePipeParent()
		if err != nil || int(pid) != os.Getppid() {
			os.Exit(2)
		}
		os.Exit(0)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestWindowsCustodyPrivatePipeIdentity$")
	cmd.Env = append(os.Environ(), "RIIDO_TEST_CUSTODY_PIPE=1")
	cmd.Stdin = bytes.NewReader([]byte("synthetic"))
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsCustodyRejectsUnregisteredAndUnattended(t *testing.T) {
	if verifyHelper(context.Background(), os.Args[0]) == nil {
		t.Fatal("unregistered test binary trusted")
	}
	for _, op := range []string{"load", "save", "delete", "confirm", "installation-key", "installation-proof"} {
		req := request{Version: 1, Operation: op, Key: strings.Repeat("c", 64)}
		if op == "save" || op == "installation-key" || op == "installation-proof" {
			req.Value = "eA=="
		}
		b, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := windowsRequest(b); !errors.Is(err, ErrInteractionRequired) {
			t.Fatal(op, err)
		}
	}
}

func TestWindowsCustodyCNGRefusesSilentPrivateOperations(t *testing.T) {
	a, err := openCNG()
	if err != nil {
		t.Fatal(err)
	}
	defer a.free(a.provider)
	for _, alg := range []string{"ECDSA_P256", "RSA"} {
		k := cngKey{api: a}
		// A NULL name creates an ephemeral fixture. Never open a persisted slot.
		r, _, _ := a.dll.NewProc("NCryptCreatePersistedKey").Call(a.provider, uintptr(unsafe.Pointer(&k.handle)), uintptr(unsafe.Pointer(wideString(alg))), 0, 0, 0)
		if r != 0 {
			t.Fatal("ephemeral key creation", r)
		}
		defer a.free(k.handle)
		if alg == "RSA" {
			size := uint32(3072)
			if err := k.set("Length", unsafe.Pointer(&size), 4); err != nil {
				t.Fatal(err)
			}
		}
		r, _, _ = a.dll.NewProc("NCryptFinalizeKey").Call(k.handle, cngSilent)
		if r != 0 {
			t.Fatal("finalization", r)
		}
		if k.policy(alg == "ECDSA_P256") == nil {
			t.Fatal("unprotected key passed policy readback")
		}
		if alg == "ECDSA_P256" {
			if _, err := k.public(); err != nil {
				t.Fatal("public point", err)
			}
			if _, err := k.signature([]byte("synthetic")); err == nil {
				t.Fatal("silent signing accepted")
			}
		} else {
			wrapped, err := k.rsa(bytes.Repeat([]byte{23}, 32), false)
			if err != nil || len(wrapped) != 384 {
				t.Fatal("native RSA-3072 OAEP", err)
			}
			if _, err := k.rsa(wrapped, true); err == nil {
				t.Fatal("silent credential unwrap accepted")
			}
		}
	}
}
