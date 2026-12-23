package main

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func TestOmittedDocument(t *testing.T) {
	args := readSelection{compact: true, omitBody: true}
	out, e := args.project("work", userapi.Work{Description: new("kept")})
	if e != nil || out["work"].(map[string]any)["description"] != "kept" {
		t.Fatal(e, out)
	}
	for _, tc := range []struct{ input, chars, body string }{{`"한글🙂"`, "3", "true"}, {`""`, "0", "false"}, {"null", "null", "null"}} {
		var w userapi.Work
		if err := json.Unmarshal([]byte(`{"id":"abc","description":"desc","document":{"id":"d","tiptapDocumentId":"tip","HTMLContent":`+tc.input+`}}`), &w); err != nil {
			t.Fatal(err)
		}
		orig := w
		w.OmitBody()
		for _, compact := range []bool{false, true} {
			v, e := (readSelection{compact: compact, omitBody: true}).project("work", userapi.WorkV2{Work: w})
			b, _ := json.Marshal(v["work"])
			for _, field := range []string{`"description":"desc"`, `"HTMLContent_omitted":true`, `"HTMLContent_chars":` + tc.chars, `"has_body":` + tc.body, `"tiptapDocumentId":"tip"`, `"id":"d"`} {
				if e != nil || !strings.Contains(string(b), field) || strings.Contains(string(b), `"HTMLContent":`) || strings.Contains(string(b), "한글") {
					t.Fatalf("missing %s: %s %v", field, b, e)
				}
			}
		}
		b, _ := json.Marshal(orig)
		if !strings.Contains(string(b), `"HTMLContent":`) {
			t.Fatal("mutated full copy")
		}
	}
}

func TestMeetingOmission(t *testing.T) {
	var m userapi.ReadMeeting
	err := json.Unmarshal([]byte(`{"documentMetadata":{"id":"doc","contentChars":0,"tiptapDocumentId":"tip"},"body":{"content":"secret"},"descriptionBody":{"status":"available","complete":true,"content":"desc"},"alternateBody":{"content":"secret"},"contentPage":{"content":"secret"}}`), &m)
	if err != nil {
		t.Fatal(err)
	}
	m.OmitBody()
	deferred := userapi.ReadMeeting{ContentPage: &userapi.ReadBodyPage{Part: "metadata", Version: "v1", NextOffset: new(10)}}
	deferred.OmitBody()
	if deferred.ContentPage == nil || deferred.ContentPage.Version != "v1" || *deferred.ContentPage.NextOffset != 10 {
		t.Fatal("lost metadata continuation")
	}
	b, _ := json.Marshal(m)
	for _, field := range []string{`"description":"desc"`, `"content_omitted":true`, `"has_body":false`, `"content_chars":0`, `"id":"doc"`} {
		if !strings.Contains(string(b), field) || strings.Contains(string(b), "secret") || strings.Contains(string(b), "documentMetadata") {
			t.Fatalf("missing %s: %s", field, b)
		}
	}
}

func TestBacklogDetailLink(t *testing.T) {
	q := userapi.InspectRequest{Kind: "backlog", WorkspaceID: "FyAWixG52kXLxhBXI9KfB", TeamID: "cShtPcBecVbeCBOIiaeH8", ID: "N6EYu7ZuKiEeqjCUWHAMd"}
	a := contextcli.Args{}
	a.Profile = "staging"
	a.APIOrigin = "https://monolith.api.riido.io"
	raw := json.RawMessage(`{"teamKey":"TEST","backlog":{"id":"` + q.ID + `","keyNumber":"OTHER-1","score":9007199254740993}}`)
	v, e := linkedBacklog(a, q, raw)
	if e != nil || !strings.Contains(string(v), "9007199254740993") || strings.Contains(string(v), "teamKey") {
		t.Fatalf("%s %v", v, e)
	}
	var data struct{ Backlog json.RawMessage }
	if err := json.Unmarshal(v, &data); err != nil {
		t.Fatal(err)
	}
	out, _ := (readSelection{compact: true}).project("backlog", data.Backlog)
	if out["backlog"].(map[string]any)["url"] != "https://staging.v2.app.riido.io/"+q.WorkspaceID+"/teams/TEST/backlogs/"+q.ID {
		t.Fatal(out)
	}
	a.Profile = "production"
	if v, _ := linkedBacklog(a, q, raw); strings.Contains(string(v), "https://") {
		t.Fatal("wrong origin")
	}
	a.APIOrigin = "https://monolith.riido.io"
	if v, _ := linkedBacklog(a, q, raw); !strings.Contains(string(v), "https://app.riido.io/") {
		t.Fatal(string(v))
	}
	if v, _ := linkedBacklog(a, q, []byte(strings.Replace(string(raw), "TEST", "../x", 1))); strings.Contains(string(v), "https://") {
		t.Fatal("invalid team key")
	}
	alias := []byte(strings.Replace(string(raw), `"teamKey"`, `"canonicalId":"`+q.ID+`","teamKey"`, 1))
	canonical := q.ID
	q.ID = q.TeamID
	if got, err := linkedBacklog(a, q, alias); err != nil || !strings.Contains(string(got), "/backlogs/"+canonical) {
		t.Fatal("lost legacy alias", err)
	}
	wrong := []byte(strings.Replace(string(alias), canonical, q.ID, 1))
	if _, e := linkedBacklog(a, q, wrong); e == nil {
		t.Fatal("wrong row")
	}
}

func TestCommentsWithinBudget(t *testing.T) {
	for _, complete := range []bool{true, false} {
		page := map[string]any{"items": []any{}, "status": "available", "complete": complete, "page": 1, "limit": 5, "nextPage": nil, "version": strings.Repeat("v", 64)}
		if !complete {
			page["nextPage"] = 2
			page["items"] = []string{"첫 댓글"}
		}
		root := map[string]any{"id": "root", "comments": page, "summary": strings.Repeat("과", 1300), "details": strings.Repeat("x", 1400)}
		ctx := map[string]any{"works": []any{root}, "rootId": "root", "workspaceId": "ws", "teamId": "team"}
		for _, inc := range [][]string{{"comments"}, {"detail", "comments"}} {
			sel := readSelection{include: inc, budget: 1000, url: "https://app.riido.io/ws/teams/TEST/tasks/root"}
			out, e := sel.project("context", ctx)
			b, _ := json.Marshal(out)
			if e != nil || utf8.RuneCount(b) > 1000 || out["url"] == nil || out["comments_complete"] != complete || out["complete"] != (complete && len(inc) == 1) || !strings.Contains(string(b), `"items":`) || !strings.Contains(string(b), `"version":`) || !complete && !strings.Contains(string(b), `"nextPage":2`) {
				t.Fatalf("%v %s", e, b)
			}
		}
	}
}

func TestBudgetWhenOtherSectionsOmitted(t *testing.T) {
	id, ws, tm := strings.Repeat("a", 21), strings.Repeat("w", 21), strings.Repeat("t", 21)
	page := map[string]any{"workspaceId": ws, "teamId": tm, "resourceId": id, "resourceKind": "component", "schemaVersion": "riido-read-comments.v2", "version": "sha256:" + strings.Repeat("v", 64), "status": "empty", "parentCommentId": nil, "items": []any{}, "limit": 1, "complete": true, "page": 1, "nextPage": nil}
	work := map[string]any{"id": id, "summary": strings.Repeat("한", 900), "comments": page}
	data := map[string]any{"rootId": id, "works": []any{work}, "teamId": tm, "workspaceId": ws}
	sel := readSelection{budget: 1000, url: "https://staging.v2.app.riido.io/" + ws + "/teams/NH/tasks/" + id, include: []string{"detail", "body", "relations", "comments"}}
	out, e := sel.project("context", data)
	raw, _ := json.Marshal(out)
	if e != nil || utf8.RuneCount(raw) > 1000 || out["complete"] != false || out["truncated"] != true || out["comments_complete"] != true || !strings.Contains(string(raw), `"items":[]`) || len(out["omitted"].([]map[string]any)) != 3 {
		t.Fatal(string(raw), e)
	}
}
