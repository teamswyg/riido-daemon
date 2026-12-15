package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestPersonalWorkTemplates(t *testing.T) {
	calls := 0
	service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Query     string
			Variables map[string]string
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		v := req.Variables
		if !strings.Contains(req.Query, "getCLIWorkTemplates(") || v["workspace"] != "qa-workspace" || v["team"] != "qa-team" {
			t.Fatal(req)
		}
		for field := range strings.FieldsSeq("templateContext templateOrder categoryOrder categoryIsDefault categoryCreatedAt categoryUpdatedAt createdAt createdBy createdById updatedAt lastUpdatedBy lastUpdatedById documentId") {
			if !strings.Contains(req.Query, field) {
				t.Fatal("missing field", field)
			}
		}
		if _, get := v["template"]; !get {
			if strings.Contains(req.Query, "content") {
				t.Fatal("listing fetched bodies")
			}
			fmt.Fprint(w, `{"data":{"getCLIWorkTemplates":[{"id":"t1","name":"요청","categoryId":"c1","categoryName":"운영","templateContext":"리뷰","categoryOrder":1,"categoryIsDefault":true,"templateOrder":5,"categoryCreatedAt":"2026-12-01T00:00:00Z","categoryUpdatedAt":"2026-12-03T00:00:00Z","updatedAt":"2026-12-15T09:01:02.123456Z","lastUpdatedBy":"지민","lastUpdatedById":"m2","documentId":"doc1","createdAt":"2026-12-14T00:00:00Z","createdBy":"서윤","createdById":"m1"},{"id":"t2","name":"요청","categoryId":"c2","categoryName":"개발","templateContext":"리뷰","categoryOrder":1,"categoryIsDefault":true,"templateOrder":5,"categoryCreatedAt":"2026-12-01T00:00:00Z","categoryUpdatedAt":"2026-12-03T00:00:00Z","updatedAt":"2026-12-15T09:01:02.123456Z","lastUpdatedBy":"지민","lastUpdatedById":"m2","documentId":"doc1","createdAt":"2026-12-15T00:00:00Z","createdBy":null}]}}`)
			return
		}
		if !strings.Contains(req.Query, "templateId:$template") {
			t.Fatal(req)
		}
		fmt.Fprint(w, `{"data":{"getCLIWorkTemplates":[{"id":"t2","name":"요청","categoryId":"c2","categoryName":"개발","templateContext":"리뷰","categoryOrder":1,"categoryIsDefault":true,"templateOrder":5,"categoryCreatedAt":"2026-12-01T00:00:00Z","categoryUpdatedAt":"2026-12-03T00:00:00Z","updatedAt":"2026-12-15T09:01:02.123456Z","lastUpdatedBy":"지민","lastUpdatedById":"m2","documentId":"doc1","createdAt":"2026-12-15T00:00:00Z","format":"tiptap_json","content":{"type":"doc","content":[{"type":"taskItem","attrs":{"checked":true},"content":[{"type":"paragraph","content":[{"type":"text","text":"검토 ","marks":[{"type":"bold"}]},{"type":"riidoMention","attrs":{"label":"서윤"}}]}]}]}}]}}`)
	})
	h := newContextHarness(t, nil)
	h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
	run := func(parts string) error {
		h.stdout.Reset()
		return runWork(h.io, strings.Fields(parts+" --workspace qa-workspace --team-id qa-team"))
	}
	for _, tc := range []struct {
		args     string
		expected []string
	}{
		{"templates", []string{"t1", "t2", "개발", "운영", "서윤 (m1)", "지민 (m2)", "정보 없음", "리뷰", "2026-12-15T09:01:02.123456Z"}},
		{"template get t2", []string{"[x] 검토 @서윤"}},
		{"template get t2 --json", []string{"tiptap_json", "bold", "riidoMention", "taskItem", "categoryIsDefault", "documentId", "lastUpdatedById", "createdById"}},
	} {
		if err := run(tc.args); err != nil {
			t.Fatal(tc.args, err, h.stderr.String())
		}
		for _, v := range tc.expected {
			if !strings.Contains(h.stdout.String(), v) {
				t.Fatal(v, h.stdout.String())
			}
		}
	}
	if err := run("template get t1"); err == nil {
		t.Fatal("wrong template returned")
	}
	for _, bad := range []string{"templates abc", "template get", "template t2", "template get t2 abc", "template get bad/id", "templates --team-id other"} {
		if run(bad) == nil {
			t.Fatal(bad)
		}
	}
	agent := newContextHarness(t, map[string]string{contextcli.EnvRunToken: "fixture-run"})
	agent.io.userSession = h.io.userSession
	if runWork(agent.io, strings.Fields("templates --workspace qa-workspace --team-id qa-team")) == nil || calls != 4 {
		t.Fatal("unexpected user request", calls)
	}
}

func TestWorkCreateTemplateFlag(t *testing.T) {
	for _, tc := range []struct {
		args string
		ok   bool
	}{
		{"create --title Review --template-id t2", true},
		{"create --title Review", true},
		{"create --title Review --description text", true},
		{"create --title Review --template-id t2 --description text", false},
		{"create --title Review --template-id t2 --description-file -", false},
		{"create --title Review --template-id t2 --template-id t1", false},
		{"create --title Review --template-id not/valid", false},
		{"update QA-1 --template-id t2", false},
	} {
		h := newContextHarness(t, nil)
		err := runWork(h.io, strings.Fields(tc.args+" --team-id qa-team --workspace qa-workspace --dry-run --json"))
		if (err == nil) != tc.ok {
			t.Fatal(tc.args, err, h.stderr.String())
		}
		if tc.ok && strings.Contains(h.stdout.String(), "templateId") != strings.Contains(tc.args, "--template-id") {
			t.Fatal(tc.args, h.stdout.String())
		}
	}
}
