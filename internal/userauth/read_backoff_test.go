package userauth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAdvisedReadRetry(t *testing.T) {
	for _, tc := range []struct {
		session bool
		status  int
		advice  string
		calls   int
	}{
		{true, 502, "", 2},
		{false, 503, "", 2},
		{true, 504, "", 2},
		{true, 429, "", 1},
		{false, 503, "invalid", 1},
		{true, 429, "0", 2},
		{false, 503, "0", 2},
		{true, 503, "60", 1},
		{false, 429, "-1", 1},
		{false, 403, "0", 1},
	} {
		t.Run(fmt.Sprint(tc), func(t *testing.T) {
			var calls atomic.Int32
			const requestBody = `{"query":"query {getMyAccountInfo{id}}"}`
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				got, err := io.ReadAll(r.Body)
				if err != nil || string(got) != requestBody || r.URL.Path != "/graphql" {
					t.Error("request changed on replay")
				}
				w.Header().Set("Retry-After", tc.advice)
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			cl, err := NewClient(configFor(srv))
			if err != nil {
				t.Fatal(err)
			}
			manager := NewManager(cl, newFakeStore(validCredential()))
			read := func(do func(context.Context, *http.Request) (*http.Response, error)) error {
				req, _ := http.NewRequest(http.MethodPost, srv.URL+"/graphql", strings.NewReader(requestBody))
				res, err := do(t.Context(), req)
				if err != nil {
					return err
				}
				defer res.Body.Close()
				if res.StatusCode != tc.status {
					t.Fatal(res.StatusCode)
				}
				return nil
			}
			if tc.session {
				err = manager.WithReadSession(t.Context(), func(s SessionReadClient) error { return read(s.DoRead) })
			} else {
				err = read(manager.DoRead)
			}
			if err != nil || int(calls.Load()) != tc.calls {
				t.Fatal(err, calls.Load())
			}
		})
	}
}

func TestAdvisedReadCancellationAndDeadline(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	if d, ok := readRetryDelay(now.Add(4*time.Second).Format(http.TimeFormat), now); !ok || d != 4*time.Second {
		t.Fatal(d, ok)
	}
	for _, s := range []string{"", "1.2", "-1", "18446744073709551616"} {
		if _, ok := readRetryDelay(s, now); ok {
			t.Fatal(s)
		}
	}
	res := &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {"3"}}, Body: http.NoBody}
	ctx, cancel := context.WithCancel(t.Context())
	timer := time.AfterFunc(10*time.Millisecond, cancel)
	defer timer.Stop()
	defer cancel()
	if ok, err := waitForReadRetry(ctx, res); ok || !errors.Is(err, context.Canceled) {
		t.Fatal(ok, err)
	}
	short, stop := context.WithTimeout(t.Context(), time.Millisecond)
	defer stop()
	if ok, err := waitForReadRetry(short, res); ok || err != nil {
		t.Fatal(ok, err)
	}
}
