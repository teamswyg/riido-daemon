package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/securecredential"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

// Only the lock, a cache miss and one protected read may run in this test.
type presenceReadStore struct {
	*securecredential.Store
	err   error
	loads int
}

func (*presenceReadStore) Lock(context.Context) (func(), error) { return func() {}, nil }
func (*presenceReadStore) LoadAccess(context.Context) ([]byte, error) {
	return nil, securecredential.ErrNotFound
}

func (s *presenceReadStore) Load(context.Context) ([]byte, error) {
	s.loads++
	return nil, fmt.Errorf("sensitive-helper-detail: %w", s.err)
}

func TestWhoamiExplainsDeviceConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		cause       error
		noInput     bool
		want, avoid string
	}{
		{"no-input", securecredential.ErrInteractionRequired, true, "기기에서 본인 확인이 필요합니다", "취소"},
		{"no-foreground", securecredential.ErrInteractionRequired, false, "기기에서 본인 확인이 필요합니다", "취소"},
		{"cancelled", securecredential.ErrCancelled, false, "본인 확인을 취소했습니다", "--no-input"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected API call") }))
			defer server.Close()
			native := &presenceReadStore{err: tc.cause}
			svc, err := standalonecli.New(standalonecli.Config{
				APIOrigin: server.URL,
				Store:     &standalonecli.ProtectedStore{Native: native, Resource: server.URL},
				OpenBrowser: func(context.Context, string) error {
					t.Error("browser opened")
					return nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			h := newContextHarness(t, nil)
			h.io.userSession = func(args contextcli.Args) (*standalonecli.Service, error) {
				if args.NoInput != tc.noInput {
					t.Fatal("unexpected input mode")
				}
				return svc, nil
			}
			args := []string{"--json"}
			if tc.noInput {
				args = append(args, "--no-input")
			}
			if exit := exitCodeOf(t, h.io.runUserWhoami(args)); exit != 3 || native.loads != 1 {
				t.Fatalf("exit %d, loads %d", exit, native.loads)
			}
			envelope := decodeEnvelope(t, h.stdout.Bytes())
			e := contextcli.ReplyError(envelope)
			if e == nil || e.Code != contextcli.CodeAuthRequired || !strings.Contains(e.Message, tc.want) {
				t.Fatalf("unexpected error: %+v", e)
			}
			for _, forbidden := range []string{tc.avoid, "auth login", "sensitive-helper-detail"} {
				if strings.Contains(h.stdout.String()+h.stderr.String(), forbidden) {
					t.Errorf("unexpected %q in output", forbidden)
				}
			}
		})
	}
}
