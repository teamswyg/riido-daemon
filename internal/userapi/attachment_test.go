package userapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type attachmentRoundTrip func(*http.Request) (*http.Response, error)

func (f attachmentRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestAttachmentDownloadHasNoAmbientCredentials(t *testing.T) {
	const prefix = "https://example.s3.ap-northeast-2.amazonaws.com/fixture?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=fixture&X-Amz-Signature="
	good := prefix + strings.Repeat("0", 64)
	for _, raw := range []string{"https://other.test/x", strings.Replace(good, "https:", "http:", 1), strings.Replace(good, "example.", "evil@", 1), strings.Replace(good, ".com/", ".com.evil.test/", 1), strings.Replace(good, ".com/", ".com:9443/", 1), prefix + "bad", good + "#fragment"} {
		if signedAttachmentURL(raw) {
			t.Fatalf("accepted unsafe address %q", raw)
		}
	}
	for _, tc := range []struct {
		name, body string
		status     int
		size       int64
		want       error
	}{
		{"ok", "내용", 200, 6, nil}, {"empty", "", 200, 0, nil}, {"short", "abc", 200, 4, ErrUnavailable}, {"extra", "abcd", 200, 3, ErrUnavailable}, {"expired", "", 403, 0, ErrPermission}, {"gone", "", 404, 0, ErrNotFound}, {"partial", "", 206, 0, ErrInvalidResponse}, {"redirect", "", 302, 0, ErrInvalidResponse}, {"failed", "", 0, 0, ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf strings.Builder
			calls := 0
			tr := attachmentRoundTrip(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != http.MethodGet || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" || req.URL.String() != good {
					t.Fatal("unexpected download request")
				}
				if tc.status == 0 {
					return nil, errors.New(good)
				}
				return &http.Response{StatusCode: tc.status, ContentLength: -1, Header: http.Header{"Location": []string{"https://other.test/"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			meta, err := fetchAttachment(t.Context(), &downloadFile{ID: "file", Name: "test", Size: &tc.size, URL: good}, &buf, tr)
			if calls != 1 || !errors.Is(err, tc.want) || err != nil && strings.Contains(err.Error(), "X-Amz") || err == nil && (meta.Size != tc.size || meta.ID != "file" || buf.String() != tc.body) {
				t.Fatalf("calls=%d meta=%v err=%v", calls, meta, err)
			}
		})
	}
}

func TestAttachmentDownloadRejectsWrongOwnerAndUntrustedLocation(t *testing.T) {
	for _, tc := range []struct {
		body string
		err  error
	}{
		{`{"errors":[{"extensions":{"code":"permission_denied"}}]}`, ErrPermission},
		{`{"data":{"getCLIAttachment":{"id":"other"}}}`, ErrInvalidResponse},
		{`{"data":{"getCLIAttachment":{"id":"file","fileSize":4,"fileName":"doc","downloadUrl":"http://localhost:8000/x"}}}`, ErrInvalidResponse},
		{`{"data":{"getCLIAttachment":null}}`, ErrInvalidResponse},
	} {
		reader := Reader{Endpoint: "https://api.example/graphql", Client: doerFunc(func(_ context.Context, r *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), "getCLIAttachment(") || !strings.Contains(string(b), `"team":"team"`) || !strings.Contains(string(b), `"work":"work"`) {
				t.Fatal("unexpected attachment query")
			}
			return response(200, tc.body), nil
		})}
		if _, err := reader.DownloadAttachment(t.Context(), "work", "team", "file", io.Discard); !errors.Is(err, tc.err) {
			t.Fatalf("got %v want %v", err, tc.err)
		}
	}
}
