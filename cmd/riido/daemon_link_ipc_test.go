package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
)

func TestDesktopInstallationLinkIPC(t *testing.T) {
	endpoint := desktopTestEndpoint(t)
	listener, cleanup, err := listenDaemonSocket(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	const resource = "https://example.test"
	const device = "dcov_fixture"
	done := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		var request contextcli.CLIInstallationLinkRequest
		if err := json.NewDecoder(conn).Decode(&request); err != nil {
			done <- err
			return
		}
		if request.Method != contextcli.IPCMethodCLIInstallationLinkInfo || request.SchemaVersion != contextcli.CLIInstallationLinkIPCSchema {
			done <- fmt.Errorf("unexpected link request %q", request.Method)
			return
		}
		done <- json.NewEncoder(conn).Encode(contextcli.CLIInstallationLinkReply{
			SchemaVersion: contextcli.CLIInstallationLinkIPCSchema, OK: true,
			Data: &contextcli.CLIInstallationLinkData{Resource: resource, DeviceID: device},
		})
	}()
	client := cliLinkDaemon{io: contextIO{
		getenv:        func(string) string { return "" },
		dial:          dialDaemonSocket,
		defaultSocket: func() (string, error) { return endpoint, nil },
	}}
	info, err := client.Info(t.Context())
	if err != nil || info.Resource != resource || info.DeviceID != device {
		t.Fatalf("installation info did not round trip: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("link responder did not finish")
	}
}

func desktopTestEndpoint(t *testing.T) string {
	t.Helper()
	var endpoint string
	if runtime.GOOS == "windows" {
		endpoint = `\\.\pipe\riido-agentd-test-` + rand.Text()
	} else {
		endpoint = daemonSocketPath(t)
	}
	return endpoint
}
