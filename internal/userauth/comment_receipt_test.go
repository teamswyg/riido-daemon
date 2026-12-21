package userauth

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCLICommentReceipt(t *testing.T) {
	const good = `{"id":"new_comment","status":201,"parentCommentId":"parent_id"}`
	for _, extension := range []string{good, "null", strings.Replace(good, "parent_id", "different", 1), strings.Replace(good, "new_comment", "other_comment", 1), strings.Replace(good, "201", "500", 1)} {
		t.Run(extension, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Query      string
					Variables  CommentWrite
					Extensions map[string]string
				}
				if json.NewDecoder(r.Body).Decode(&req) != nil || !strings.Contains(req.Query, "inputFormat:$inputFormat") || req.Variables.InputFormat != "html" || req.Variables.ParentID != "parent_id" || req.Variables.Key != "test-id" || req.Extensions["riidoComment"] != "full" {
					t.Error("input or extension missing")
				}
				fmt.Fprintf(w, `{"data":{"addComponentCommentOnce":"new_comment"},"extensions":{"riidoComment":%s}}`, extension)
			}))
			defer server.Close()
			cfg := configFor(server)
			cfg.Scopes = []string{CommentWriteScope}
			c, err := NewClient(cfg)
			if err != nil {
				t.Fatal(err)
			}
			grant := Credential{TokenType: "Bearer", AccessToken: "fixture", Scope: CommentWriteScope}
			q := CommentWrite{Action: "REPLY", Body: "<strong>yes</strong>", InputFormat: "html", Key: "test-id", ParentID: "parent_id", Receipt: new(CommentReceipt)}
			id, err := c.SubmitComment(t.Context(), grant, q)
			if err != nil || id != "new_comment" || (q.Receipt.ID == id) != (extension == good) {
				t.Fatalf("wrong receipt %q %+v %v", id, q.Receipt, err)
			}
		})
	}
}
