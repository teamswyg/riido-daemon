package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func partialContext(t *testing.T) (map[string]any, map[string]any) {
	t.Helper()
	var scope map[string]any
	if err := json.Unmarshal([]byte(userReadScopeFixture), &scope); err != nil {
		t.Fatal(err)
	}
	scope["status"] = "partial"
	root := scope["works"].([]any)[0].(map[string]any)
	root["partsStatus"] = []any{map[string]any{"name": "details", "status": "available", "complete": true}, map[string]any{"name": "comments", "status": "partial", "complete": false}}
	page := root["comments"].(map[string]any)
	page["items"] = make([]any, 20)
	page["status"], page["complete"], page["nextPage"] = "partial", false, 2
	return scope, page
}

func TestContextVersionedCommentsLimit(t *testing.T) {
	for _, version := range []string{"1", "2"} {
		t.Run(version, func(t *testing.T) {
			scope, page := partialContext(t)
			args := []string{"get", "--work", "work-one", "--locator-version", version, "--include", "comments", "--comments-limit", "30", "--budget-chars", "200000", "--json"}
			if version == "2" {
				root := scope["works"].([]any)[0].(map[string]any)
				body := root["body"].(map[string]any)
				for _, row := range []map[string]any{scope, root, body, page} {
					row["teamId"] = nil
					row["workspaceId"] = "workspace-one"
				}
				scope["schemaVersion"] = "riido-read-scope.v2"
				root["details"].(map[string]any)["componentType"] = "project"
				body["resourceKind"] = "component"
				body["schemaVersion"] = "riido-read-body.v2"
				page["schemaVersion"] = "riido-read-comments.v2"
				args = append(args, "--workspace", "workspace-one")
			} else {
				args = append(args, "--team-id", "team-one")
			}
			calls := 0
			service := commentService(t, func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Query     string
					Variables map[string]any
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				if strings.Contains(request.Query, "resolveCLIWorkReference") {
					fmt.Fprint(w, `{"data":{"resolveCLIWorkReference":{"schemaVersion":"riido-work-reference.v2","workspaceId":"workspace-one","teamId":null,"id":"work-one","key":"","keyNumber":"","componentType":"project"}}}`)
					return
				}
				calls++
				if calls == 1 {
					raw, _ := json.Marshal(scope)
					fmt.Fprintf(w, `{"data":{"getComponentReadScope":%s}}`, raw)
					return
				}
				q := request.Variables
				if !strings.Contains(request.Query, "getReadScopeComments") || q["page"] != float64(1) || q["limit"] != float64(30) || q["resourceId"] != "work-one" || q["teamId"] != scope["teamId"] || q["workspaceId"] != scope["workspaceId"] || q["version"] != page["version"] {
					t.Errorf("query %#v", q)
				}
				page["items"], page["limit"], page["status"], page["complete"], page["nextPage"] = make([]any, 30), 30, "available", true, nil
				raw, _ := json.Marshal(page)
				fmt.Fprintf(w, `{"data":{"getReadScopeComments":%s}}`, raw)
			})
			h := newContextHarness(t, nil)
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
			if err := runContext(h.io, args); err != nil {
				t.Fatal(err, h.stdout.String())
			}
			env := decodeEnvelope(t, h.stdout.Bytes())
			data := env.Data.(map[string]any)
			result := data["context"].(map[string]any)["works"].([]any)[0].(map[string]any)["comments"].(map[string]any)
			if calls != 2 || len(result["items"].([]any)) != 30 || data["comments_complete"] != true || data["complete"] != true || len(env.Warnings) > 0 {
				t.Fatal(calls, h.stdout.String())
			}
		})
	}
}

func TestSelectedContextStatusAndPage(t *testing.T) {
	scope, page := partialContext(t)
	s := readSelection{include: []string{"detail"}}
	out, err := s.project("context", scope)
	if err != nil || out["complete"] != true || out["context"].(map[string]any)["status"] != "available" {
		t.Error(err, out)
	}
	page["items"], page["status"], page["complete"], page["nextPage"] = make([]any, 15), "available", true, nil
	s = readSelection{include: []string{"comments"}, limitComments: true, comments: 10}
	out, err = s.project("context", scope)
	c := out["context"].(map[string]any)["works"].([]any)[0].(map[string]any)["comments"].(map[string]any)
	if err != nil || fmt.Sprint(c["limit"]) != "10" || fmt.Sprint(c["nextPage"]) != "2" || c["status"] != "partial" || len(c["items"].([]any)) != 10 || out["complete"] != false {
		t.Error(err, c)
	}
}

func TestSelectedContextWireBudget(t *testing.T) {
	scope, _ := partialContext(t)
	s := readSelection{include: []string{"detail"}}
	out, _ := s.project("context", scope)
	out["mode"], out["live"] = "user", true
	raw, _ := json.Marshal(out)
	for _, n := range []int{256, utf8.RuneCount(raw) - 1, utf8.RuneCount(raw)} {
		s.budget = n
		got, e := s.project("context", scope)
		got["mode"], got["live"] = "user", true
		b, _ := json.Marshal(got)
		if e != nil || utf8.RuneCount(b) > n {
			t.Errorf("budget=%d got=%d err=%v", n, utf8.RuneCount(b), e)
		}
	}
}
