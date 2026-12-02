package userauth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestRunRecordVersionConflictRemainsAvailableForMerge(t *testing.T) {
	const origin = "https://monolith.riido.io"
	ticket := "riido_cli_session_v1_" + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	ver := 1
	input := RunInput{RunID: "run", IfVersion: &ver, Entries: []RunEntry{{Kind: "decision", SourceID: "message", Text: "summary"}}}
	target := SessionWrite{WorkspaceID: "ws", TaskID: "task", ThreadID: "thread", Action: "run-brief-put", Key: "save", LeaseID: strings.Repeat("a", 64)}
	attempts := 0
	client := &Client{config: Config{Resource: origin, Scopes: []string{SessionWriteScope}}, http: &http.Client{Transport: sessionRoundTrip(func(r *http.Request) (*http.Response, error) {
		attempts++
		status := 200
		var payload string
		switch r.URL.String() {
		case origin + "/graphql":
			var exchange struct {
				Variables map[string]string `json:"variables"`
			}
			if json.NewDecoder(r.Body).Decode(&exchange) != nil || exchange.Variables["action"] != target.Action || exchange.Variables["contentDigest"] == "" || r.Header.Get("Authorization") != "Bearer approved" {
				t.Fatal("bad consent exchange")
			}
			payload = `{"data":{"createCLISessionWriteTicket":"` + ticket + `"}}`
		case "https://ai-api.riido.io/v1/cli/run-record":
			var operation struct {
				SessionWrite
				Input RunInput `json:"input"`
			}
			if json.NewDecoder(r.Body).Decode(&operation) != nil || operation.Input.RunID != "run" || operation.ContentDigest == "" || r.Header.Get("Authorization") != "Bearer "+ticket {
				t.Fatal("bad record write")
			}
			status = http.StatusConflict
			payload = `{"error":"BRIEF_VERSION_CONFLICT","current":{"run_id":"run","version":2,"entries":[],"steps":[],"stale_sources":["message"]}}`
		default:
			t.Fatalf("unexpected route %s", r.URL.Path)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(payload)), Header: http.Header{}}, nil
	})}}
	grant := Credential{AccessToken: "approved", TokenType: "Bearer", Scope: SessionWriteScope}
	v, err := client.WriteRunRecord(context.Background(), grant, target, "actor", input)
	if !errors.Is(err, ErrBriefVersion) || v.Version != 2 || len(v.Stale) != 1 || attempts != 2 {
		t.Fatalf("wrong conflict %+v %v", v, err)
	}
	grant.Scope = CommentWriteScope
	if _, err = client.WriteRunRecord(context.Background(), grant, target, "actor", input); err == nil || attempts != 2 {
		t.Fatal("wrong scope consumed")
	}
}
