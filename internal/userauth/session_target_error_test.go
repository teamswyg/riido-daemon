package userauth

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestExternalSessionTargetErrors(t *testing.T) {
	const origin = "https://monolith.riido.io"
	ticket := "riido_cli_session_v1_" + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	grant := Credential{AccessToken: "approved", TokenType: "Bearer", Scope: SessionWriteScope}
	for _, action := range []string{"link", "push", "run-step-start"} {
		t.Run(action, func(t *testing.T) {
			unavailable := "SESSION_NOT_CONFIRMED"
			if action == "run-step-start" {
				unavailable = "RUN_UNAVAILABLE"
			}
			for _, tc := range []struct {
				status int
				code   string
			}{{404, "SESSION_TARGET_NOT_FOUND"}, {403, "SESSION_NOT_AUTHORIZED"}, {503, unavailable}} {
				t.Run(http.StatusText(tc.status), func(t *testing.T) {
					client := &Client{config: Config{Resource: origin, Scopes: []string{SessionWriteScope}}, http: &http.Client{Transport: sessionRoundTrip(func(req *http.Request) (*http.Response, error) {
						status, body := tc.status, `{"error":"internal target details"}`
						if status == http.StatusNotFound {
							body = strings.Repeat(body, 8192)
						}
						if req.URL.Path == "/graphql" {
							status, body = http.StatusOK, `{"data":{"createCLISessionWriteTicket":"`+ticket+`"}}`
						}
						return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
					})}}
					target := SessionWrite{WorkspaceID: "ws", TaskID: "task", ThreadID: "thread", Key: "request", Action: action}
					var err error
					switch action {
					case "link":
						_, err = client.SubmitSessionWrite(t.Context(), grant, target, "actor")
					case "push":
						target.LeaseID = strings.Repeat("a", 64)
						_, err = client.SubmitSessionPush(t.Context(), grant, target, "actor", "read", "summary")
					case "run-step-start":
						target.LeaseID = strings.Repeat("a", 64)
						_, err = client.WriteRunRecord(t.Context(), grant, target, "actor", RunInput{RunID: "run", Title: "step"})
					}
					var remote *Error
					if !errors.As(err, &remote) || remote.Code != tc.code || strings.Contains(err.Error(), "internal target details") {
						t.Fatalf("status %d: got %v, want %s", tc.status, err, tc.code)
					}
				})
			}
		})
	}
}
