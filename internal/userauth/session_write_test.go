package userauth

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"
)

type sessionRoundTrip func(*http.Request) (*http.Response, error)

func (f sessionRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestSessionWriteBindsHostsScopesAndTarget(t *testing.T) {
	const origin = "https://monolith.riido.io"
	const cp = "https://ai-api.riido.io/v1/cli/session-leases"
	lease := strings.Repeat("a", 64)
	ticket := "riido_cli_session_v1_" + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	attempts := 0
	transport := sessionRoundTrip(func(r *http.Request) (*http.Response, error) {
		attempts++
		raw, _ := io.ReadAll(r.Body)
		var body string
		switch r.URL.String() {
		case origin + "/graphql":
			if r.Header.Get("Authorization") != "Bearer approved" || !strings.Contains(string(raw), "createCLISessionWriteTicket") || !strings.Contains(string(raw), "expectedUserId") {
				t.Fatal("issuer request")
			}
			body = `{"data":{"createCLISessionWriteTicket":"` + ticket + `"}}`
		case cp:
			if r.Header.Get("Authorization") != "Bearer "+ticket || !strings.Contains(string(raw), `"thread_id":"thread"`) {
				t.Fatal("final request")
			}
			body = `{"lease_id":"` + lease + `","state":"active","expires_at":"2030-01-02T12:00:00Z"}`
		default:
			t.Fatal("unexpected route")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": []string{"application/json"}}}, nil
	})
	client := &Client{config: Config{Resource: origin, Scopes: []string{SessionWriteScope}}, http: &http.Client{Transport: transport}}
	grant := Credential{AccessToken: "approved", TokenType: "Bearer", Scope: SessionWriteScope}
	target := SessionWrite{WorkspaceID: "workspace", TaskID: "task", ThreadID: "thread", Action: "link", Key: "req"}
	result, err := client.SubmitSessionWrite(context.Background(), grant, target, "user")
	if err != nil || result.LeaseID != lease || attempts != 2 {
		t.Fatal("write", err, attempts)
	}
	grant.Scope = CommentWriteScope
	if _, err = client.SubmitSessionWrite(context.Background(), grant, target, "user"); err == nil || attempts != 2 {
		t.Fatal("comment scope")
	}
}
