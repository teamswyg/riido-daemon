package userauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSessionPushReturnsBoundJobAndSignsSummaryDigest(t *testing.T) {
	const mono = "https://monolith.riido.io"
	ticket := "riido_cli_session_v1_" + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	expected := fmt.Sprintf("%x", sha256.Sum256([]byte("summary")))
	lease := strings.Repeat("a", 64)
	id := "job_" + strings.Repeat("b", 64)
	now := time.Now()
	recipients := 0
	const readGrant = "original-read-grant"
	transport := sessionRoundTrip(func(r *http.Request) (*http.Response, error) {
		recipients++
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var response string
		switch r.URL.String() {
		case mono + "/graphql":
			var gql struct {
				Query     string
				Variables map[string]string
			}
			if json.Unmarshal(raw, &gql) != nil || gql.Variables["readSessionId"] != readGrant || !strings.Contains(gql.Query, "$readSessionId:String") {
				t.Error("ticket must reference the login used to resolve the thread")
			}
			if r.Header.Get("Authorization") != "Bearer scoped" || !strings.Contains(string(raw), expected) || strings.Contains(string(raw), "summary") {
				t.Error("unexpected authorization request")
			}
			response = `{"data":{"createCLISessionWriteTicket":"` + ticket + `"}}`
		case "https://ai-api.riido.io/v1/cli/session-push":
			if strings.Contains(string(raw), readGrant) || strings.Contains(string(raw), "readSessionId") || r.Header.Get("Authorization") != "Bearer "+ticket || !strings.Contains(string(raw), expected) || !strings.Contains(string(raw), `"summary":"summary"`) {
				t.Error("unexpected queue request")
			}
			result := JobStatus{ID: id, WorkspaceID: "ws", WorkID: "task", ThreadID: "thread", State: "queued", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
			body, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			response = string(body)
		default:
			t.Fatalf("unexpected path %s", r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(response)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
	})
	c := &Client{config: Config{Resource: mono, Scopes: []string{SessionWriteScope}}, http: &http.Client{Transport: transport}}
	target := SessionWrite{WorkspaceID: "ws", TaskID: "task", ThreadID: "thread", Action: "push", Key: "request", LeaseID: lease}
	grant := Credential{TokenType: "Bearer", Scope: SessionWriteScope, AccessToken: "scoped"}
	job, err := c.SubmitSessionPush(context.Background(), grant, target, "actor", readGrant, "summary")
	if err != nil || job.ID != id || job.State != "queued" || recipients != 2 {
		t.Fatalf("push %s err %v calls %d", job.ID, err, recipients)
	}
	if _, err = c.SubmitSessionPush(context.Background(), grant, target, "actor", readGrant, " "); err == nil || recipients != 2 {
		t.Fatal("accepted an empty summary")
	}
	if _, err = c.SubmitSessionPush(context.Background(), grant, target, "actor", "", "summary"); err == nil || recipients != 2 {
		t.Fatal("accepted push without the original read grant")
	}
}
