package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"runtime"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/logging"
	"github.com/teamswyg/riido-daemon/pkg/lifecycle"
)

// Exercise the exact line-oriented wire request used by Desktop's
// requestDaemonIdleShutdown. No real daemon, updater or PID is involved.
func TestDesktopIdleUpdateIPC(t *testing.T) {
	var endpoint string
	if runtime.GOOS == "windows" {
		endpoint = `\\.\pipe\riido-agentd-test-` + rand.Text()
	} else {
		endpoint = daemonSocketPath(t)
	}
	listener, cleanup, err := listenDaemonSocket(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	shutdown := make(chan lifecycle.ShutdownLevel, 2)
	for _, tc := range []struct {
		name    string
		prepare func(context.Context) bool
		want    string
	}{
		{"unknown", nil, "deferred"},
		{"busy", func(context.Context) bool { return false }, "deferred"},
		{"idle", func(context.Context) bool { return true }, "accepted"},
	} {
		done := make(chan error, 1)
		go func() {
			conn, acceptErr := listener.Accept()
			if acceptErr == nil {
				handleDaemonConn(conn, startFlags{socket: endpoint}, daemonSettings{prepareIdleUpdate: tc.prepare}, time.Now(), nil, nil, nil, shutdown, logging.NewWriterLogger(io.Discard))
			}
			done <- acceptErr
		}()
		reply := desktopIdleUpdateReply(t, endpoint)
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("daemon handler did not finish")
		}
		if reply["shutdown"] != tc.want {
			t.Fatalf("%s: unexpected response %v", tc.name, reply)
		}
		if tc.want == "accepted" {
			if reply["shutdown_level"] != lifecycle.ShutdownGraceful.String() || len(shutdown) != 1 || <-shutdown != lifecycle.ShutdownGraceful {
				t.Fatal("idle update requires one graceful shutdown")
			}
		} else if len(shutdown) != 0 || reply["reason"] != "execution_or_delivery_pending" {
			t.Fatalf("%s: update did not defer safely", tc.name)
		}
	}
}

func desktopIdleUpdateReply(t *testing.T, endpoint string) map[string]string {
	t.Helper()
	conn, err := dialDaemonSocket(endpoint, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, "{\"method\":\"shutdown-if-idle\"}\n"); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(io.LimitReader(conn, 64*1024)).ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var reply map[string]string
	if err := json.Unmarshal(line, &reply); err != nil {
		t.Fatal(err)
	}
	return reply
}
