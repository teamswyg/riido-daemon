package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestSearchDuplicateKeys(t *testing.T) {
	const first = `{"kind":"component","id":"work-a","teamId":"team-one","componentType":"task","key":"SC-1","keyNumber":"1","title":"one","matchedFields":["key"],"updatedAt":"2026-10-28T00:00:00Z"}`
	for _, query := range []string{"sc-1", "1"} {
		service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
			var req struct{ Variables map[string]any }
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Variables["cursor"] != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			second := strings.NewReplacer("work-a", "work-b", "team-one", "team-two").Replace(first)
			fmt.Fprintf(w, `{"data":{"searchWorkspaceWork":{"schemaVersion":"riido-work-search.v1","workspaceId":"workspace-one","query":%q,"limit":20,"complete":false,"nextCursor":"cGFnZS10d28","items":[%s,%s]}}}`, query, first, second)
		})
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
		err := runWork(h.io, []string{"search", "--workspace", "workspace-one", "--query", query, "--json"})
		if !errors.Is(err, reportedExit{code: contextcli.ExitIncomplete}) || !strings.Contains(h.stdout.String(), "SEARCH_INCOMPLETE") {
			t.Fatalf("%v %s", err, h.stdout.String())
		}
		data := decodeEnvelope(t, h.stdout.Bytes()).Data.(map[string]any)
		search := data["search"].(map[string]any)
		matches, _ := search["exact_key_matches"].([]any)
		note, _ := search["ambiguity_note"].(string)
		if len(matches) != 2 || matches[1].(map[string]any)["id"] != "work-b" || note == "" || search["nextCursor"] != "cGFnZS10d28" || data["exactMatch"] != nil {
			t.Errorf("%s", h.stdout.String())
		}
	}
}

func TestDocumentReadonlyFields(t *testing.T) {
	for _, tc := range []struct {
		body, extra string
		want        any
	}{
		{"가🙂", `,"source_html_chars":9`, float64(9)}, {"", `,"source_html_chars":0`, float64(0)}, {"legacy", "", nil},
	} {
		rev := strings.Repeat("a", 64)
		service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Riido-Representation") != "readonly_markdown" {
				t.Fatal("wrong representation")
			}
			fmt.Fprintf(w, `{"success":true,"team_id":"team-one","resource_id":"work-one","resource_type":"component","revision":%q,"document_id":"doc-one","content":%q,"format":"readonly_markdown"%s}`, rev, tc.body, tc.extra)
		})
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
		if err := runDocument(h.io, []string{"get", "work-one", "--team-id", "team-one", "--kind", "component", "--representation", "readonly_markdown", "--json"}); err != nil {
			t.Fatalf("%v %s", err, h.stdout.String())
		}
		data := decodeEnvelope(t, h.stdout.Bytes()).Data.(map[string]any)
		if data["source_html_chars"] != tc.want || data["editable"] != false || data["readonly_content"] != tc.body || data["content"] != tc.body || data["revision"] != rev || data["edit_note"] == nil {
			t.Errorf("%v", data)
		}
	}
}

func TestMeetingDocumentComparison(t *testing.T) {
	for _, tc := range []struct {
		flags []string
		meta  string
		want  bool
	}{
		{nil, "true", true},
		{[]string{"--view", "compact", "--include-body", "true"}, "true", true},
		{[]string{"--include-body", "false"}, "true", false},
		{[]string{"--view", "compact"}, "true", false},
		{nil, "false", false},
		{nil, "null", false},
	} {
		service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
			var req struct{ Query string }
			if json.NewDecoder(r.Body).Decode(&req) != nil || !strings.Contains(req.Query, "deletedAt") || tc.want && !strings.Contains(req.Query, "contentSameAsHTMLContent") {
				t.Errorf("missing comparison fields")
			}
			got := strings.Replace(userMeetingScopeFixture, `"details":{`, `"documentMetadata":{"id":"doc-one","tiptapDocumentId":"tip-one","contentSameAsHTMLContent":`+tc.meta+`},"details":{"deletedAt":null,`, 1)
			fmt.Fprintf(w, `{"data":{"getMeetingReadScope":%s}}`, got)
		})
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
		if err := runMeeting(h.io, append([]string{"get", "meeting-one", "--team-id", "team-one", "--json"}, tc.flags...)); err != nil {
			t.Fatalf("%v %s", err, h.stdout.String())
		}
		data := decodeEnvelope(t, h.stdout.Bytes()).Data.(map[string]any)["meeting"].(map[string]any)
		doc, _ := data["document"].(map[string]any)
		deleted, present := data["details"].(map[string]any)["deletedAt"]
		if !present || deleted != nil || data["documentMetadata"] != nil || (doc["content_same_as_HTMLContent"] == true) != tc.want {
			t.Errorf("flags=%v document=%v", tc.flags, doc)
		}
	}
}

func TestCommentAuthorProjection(t *testing.T) {
	for _, view := range []string{"full", "compact"} {
		service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"data":{"getCommentReplies":[{"id":"reply-one","status":"active","body":"답글","createdAt":"2026-10-28T00:00:00.000Z","updatedAt":"2026-10-28T00:01:00.000Z","author":null,"workspaceAuthor":{"id":"member-one","nickname":"작성자","status":"active"},"isFromSlack":false,"slackMessageUrl":null,"isFromDiscord":false,"discordMessageUrl":null}]}}`)
		})
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
		if err := runWork(h.io, []string{"replies", "work-one", "--team-id", "team-one", "--comment-id", "comment-one", "--view", view, "--json"}); err != nil {
			t.Fatalf("%v %s", err, h.stdout.String())
		}
		reply := decodeEnvelope(t, h.stdout.Bytes()).Data.(map[string]any)["replies"].([]any)[0].(map[string]any)
		author, _ := reply["author"].(map[string]any)
		if author["type"] != "workspaceMember" || author["id"] != "member-one" || author["nickname"] != "작성자" || (reply["workspaceAuthor"] != nil) != (view == "full") {
			t.Errorf("view=%s reply=%v", view, reply)
		}
	}
}

func TestCommentAuthorScopeProjection(t *testing.T) {
	raw := []json.RawMessage{
		json.RawMessage(`{"author":{"id":"team","workspaceProfile":{"nickname":"Nick"}},"workspaceAuthor":{"id":"workspace","nickname":"Other"}}`),
		json.RawMessage(`{"author":null,"workspaceAuthor":{"id":"workspace","nickname":"Other","private":"not-in-compact"}}`),
		json.RawMessage(`{"author":null,"workspaceAuthor":null}`),
	}
	rows, err := projectedComments(raw, true)
	if err != nil || len(rows) != 3 || !strings.Contains(string(rows[0]), `"type":"teamMember"`) || strings.Contains(string(rows[0]), "Other") || !strings.Contains(string(rows[1]), `"type":"workspaceMember"`) || strings.Contains(string(rows[1]), "private") || string(rows[2]) != `{"author":null}` {
		t.Fatalf("%s: %v", rows, err)
	}
}
