package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Keep the only server instance occupied even after acknowledging the request.
// A fresh client sees the same dial timeout here as it does for a missing pipe.
func TestWindowsIdleStopRequiresPipeRemoval(t *testing.T) {
	endpoint := desktopTestEndpoint(t)
	ln, cleanup, err := listenDaemonSocket(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	release := make(chan struct{})
	defer close(release)
	ready := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			ready <- err
			return
		}
		defer conn.Close()
		var request daemonRequest
		if err := json.NewDecoder(conn).Decode(&request); err != nil {
			ready <- err
			return
		}
		if request.Method != "shutdown-if-idle" || request.Force {
			ready <- fmt.Errorf("unexpected shutdown method")
			return
		}
		ready <- json.NewEncoder(conn).Encode(map[string]string{"shutdown": "accepted"})
		<-release
	}()
	err = shutdownIdleDaemon(endpoint, time.Second)
	select {
	case peerErr := <-ready:
		if peerErr != nil {
			t.Fatal(peerErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("missing acknowledgement")
	}
	if err == nil || !strings.Contains(err.Error(), "still pending") {
		t.Fatalf("occupied pipe was not reported pending: %v", err)
	}
	if conn, err := dialDaemonSocket(endpoint, 100*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		if conn != nil {
			_ = conn.Close()
		}
		t.Fatalf("expected the ordinary busy-pipe dial to time out: %v", err)
	}
}

func TestWindowsIdleStopAfterPipeRemoval(t *testing.T) {
	endpoint := desktopTestEndpoint(t)
	ln, cleanup, err := listenDaemonSocket(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	done := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			var request daemonRequest
			if err = json.NewDecoder(conn).Decode(&request); err == nil {
				err = json.NewEncoder(conn).Encode(map[string]string{"shutdown": "accepted"})
			}
			_ = conn.Close()
		}
		done <- err
	}()
	if err := shutdownIdleDaemon(endpoint, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestWindowsIdleStopUncertainPath(t *testing.T) {
	if waitIdleDaemonClosedUntil("invalid", time.Now().Add(200*time.Millisecond)) {
		t.Fatal("invalid pipe reported closed")
	}
	if waitIdleDaemonClosedUntil(desktopTestEndpoint(t), time.Now().Add(40*time.Millisecond)) {
		t.Fatal("a single missing observation reported closure")
	}
}
