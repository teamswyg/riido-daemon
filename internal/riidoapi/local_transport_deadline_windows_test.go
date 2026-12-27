package riidoapi

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"testing"
	"time"
)

func TestWindowsNamedPipeClientDeadline(t *testing.T) {
	pipe := `\\.\pipe\riido-deadline-` + rand.Text()
	ln, cleanup, err := ListenLocalEndpoint(LocalTransportWindowsNamedPipe, pipe)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	release := make(chan struct{}, 1)
	defer close(release)
	done := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		select {
		case <-release:
		case <-time.After(4 * time.Second):
		}
		_, err = conn.Write([]byte{42})
		done <- err
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	client, err := dialNamedPipe(ctx, pipe)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.SetDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	var b [1]byte
	if n, err := client.Read(b[:]); n != 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("stalled response did not time out: n=%d err=%v", n, err)
	}
	if err := client.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	release <- struct{}{}
	if n, err := client.Read(b[:]); n != 1 || err != nil || b[0] != 42 {
		t.Fatalf("read after deadline reset: n=%d err=%v", n, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
