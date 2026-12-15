package userauth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestTransientCommentBrowserApprovalAndFixedMutation(t *testing.T) {
	key := fixtureInstallationKey()
	write := CommentWrite{ComponentID: "task", TeamID: "team", ExpectedUserID: "account", Body: "<plain text>", Key: "retry-key"}
	posted := 0
	response := "{\"data\":{\"addComponentCommentOnce\":\"comment_fixture\"}}"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/cli/installation-intents":
			var v map[string]string
			if err := json.NewDecoder(r.Body).Decode(&v); err != nil || v["scope"] != CommentWriteScope {
				t.Error("wrong intent scope", err)
			}
			writeFixtureIntent(w, key, time.Now().Add(time.Minute).Unix())
		case "/oauth/token":
			fmt.Fprint(w, `{"access_token":"fixture-comment","token_type":"Bearer","scope":"comment:write","expires_in":120}`)
		case "/graphql":
			posted++
			var input struct {
				Query     string
				Variables CommentWrite
			}
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer fixture-comment" || json.NewDecoder(r.Body).Decode(&input) != nil || input.Variables != write || !strings.Contains(input.Query, "addComponentCommentOnce(") {
				t.Error("fixed mutation failed")
			}
			fmt.Fprint(w, response)
		default:
			t.Error("unexpected path")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	cfg := configFor(server)
	cfg.Scopes = []string{CommentWriteScope}
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	flow, err := c.BeginInstallationAuthorization(t.Context(), key, func(_ context.Context, p InstallationProof) (string, error) {
		if p.Scope != CommentWriteScope {
			t.Fatal("missing signed scope")
		}
		return "MAYCAQECAQE", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer flow.Close()
	u, _ := url.Parse(flow.URL)
	if u.Query().Get("scope") != CommentWriteScope {
		t.Fatal("missing browser consent")
	}
	callback, err := http.Get(flow.RedirectURI + "?state=" + url.QueryEscape(u.Query().Get("state")) + "&code=comment-code")
	if err != nil {
		t.Fatal(err)
	}
	callback.Body.Close()
	grant, err := flow.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	id, err := c.SubmitComment(t.Context(), grant, write)
	if err != nil || id != "comment_fixture" {
		t.Fatalf("receipt %q %v", id, err)
	}
	response = `{"errors":[{"message":"fixture policy error"}],"data":null}`
	if _, err := c.SubmitComment(t.Context(), grant, write); err == nil {
		t.Error("reported success on unconfirmed mutation")
	}
	invalid := grant
	invalid.Scope = "read"
	if _, err := c.SubmitComment(t.Context(), invalid, write); err == nil {
		t.Error("read grant used for comment")
	}
	invalid = grant
	invalid.RefreshToken = "refresh"
	if _, err := c.SubmitComment(t.Context(), invalid, write); err == nil {
		t.Error("long-lived grant used for comment")
	}
	if posted != 2 {
		t.Fatalf("unexpected post count %d", posted)
	}
}

func TestWorkspaceCommentChangeUsesApprovedActionAndTarget(t *testing.T) {
	for _, action := range []string{"REPLY", "UPDATE", "DELETE", "REACT"} {
		t.Run(action, func(t *testing.T) {
			change := CommentWrite{Action: action, ExpectedUserID: "account", TeamID: "team", ComponentID: "task", WorkspaceID: "workspace", ParentGrantID: "login", Key: "retry"}
			if action == "REACT" {
				change.Emoji = "👍"
				if change.Scope() != ReactionWriteScope {
					t.Fatal(change.Scope())
				}
			} else if action != "DELETE" {
				change.Body = "text"
			}
			change.CommentID = "own_comment"
			if action == "REPLY" {
				change.ParentID = "parent_id"
				change.CommentID = ""
			}
			posts := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				posts++
				var payload struct {
					Query     string
					Variables map[string]json.RawMessage
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Fatal(err)
				}
				if action == "REPLY" {
					if string(payload.Variables["parentId"]) != `"parent_id"` || !strings.Contains(payload.Query, "parentId:$parentId") {
						t.Error("reply lost parent")
					}
					fmt.Fprint(w, `{"data":{"addComponentCommentOnce":"new_reply"}}`)
					return
				}
				var received CommentWrite
				if err := json.Unmarshal(payload.Variables["input"], &received); err != nil || received != change || !strings.Contains(payload.Query, "applyCLICommentChange(") {
					t.Error("management input changed", err)
				}
				fmt.Fprint(w, `{"data":{"applyCLICommentChange":"own_comment"}}`)
			}))
			defer server.Close()
			cfg := configFor(server)
			cfg.Scopes = []string{change.Scope()}
			c, err := NewClient(cfg)
			if err != nil {
				t.Fatal(err)
			}
			grant := Credential{AccessToken: "fixture", TokenType: "Bearer", Scope: change.Scope()}
			wrong := grant
			wrong.Scope = "read"
			if _, err = c.SubmitComment(t.Context(), wrong, change); err == nil {
				t.Fatal("accepted read grant")
			}
			if _, err = c.SubmitComment(t.Context(), grant, change); err != nil || posts != 1 {
				t.Fatalf("posts %d: %v", posts, err)
			}
		})
	}
}
