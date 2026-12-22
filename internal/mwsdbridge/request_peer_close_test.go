package mwsdbridge

import (
	"errors"
	"net"
	"strings"
	"syscall"
	"testing"
)

func TestResponseAlreadyBufferedWhenPeerCloses(t *testing.T) {
	errClosed := &net.OpError{Op: "close", Net: "unix", Err: syscall.ENOTCONN}
	for _, tc := range []struct {
		name, reply string
		valid       bool
	}{
		{"complete", `{"ok":true,"method":"status","data":{"value":"ready"}}`, true},
		{"empty", "", false},
		{"truncated", `{"ok":true,"method":"status","data":`, false},
		{"other method", `{"ok":true,"method":"other","data":{"value":"ready"}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := readResponseStream(strings.NewReader(tc.reply), errClosed)
			if err != nil {
				t.Fatal(err)
			}
			var data struct{ Value string }
			err = decodeResponse("status", body, &data)
			if tc.valid {
				if err != nil || data.Value != "ready" {
					t.Fatalf("reply %q: %v", data.Value, err)
				}
			} else if err == nil {
				t.Fatal("invalid reply was accepted")
			}
		})
	}
	ioFailure := errors.New("connection write failure")
	if _, err := readResponseStream(strings.NewReader(""), ioFailure); !errors.Is(err, ioFailure) {
		t.Fatalf("lost stream error: %v", err)
	}
}
